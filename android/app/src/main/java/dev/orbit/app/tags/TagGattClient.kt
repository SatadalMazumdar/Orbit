// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.tags

import android.annotation.SuppressLint
import android.bluetooth.BluetoothDevice
import android.bluetooth.BluetoothGatt
import android.bluetooth.BluetoothGattCallback
import android.bluetooth.BluetoothGattCharacteristic
import android.bluetooth.BluetoothManager
import android.bluetooth.BluetoothProfile
import android.bluetooth.BluetoothStatusCodes
import android.content.Context
import android.os.Build
import java.util.UUID
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withTimeoutOrNull

/**
 * One GATT link to a plain Bluetooth tag, as suspend calls over [BluetoothGattCallback]. [auto] = background
 * connection (`autoConnect`: the stack reconnects by itself whenever the tag is in range, no scanning or wake locks
 * on Orbit's side); otherwise a direct connect that is closed on the first drop. One operation at a time.
 * [onLink] fires on every ready (services discovered) / drop transition.
 */
@SuppressLint("MissingPermission") // every caller checks BLUETOOTH_CONNECT first (BluetoothCollector.hasPermission)
internal class TagGattClient(
    private val app: Context,
    val mac: String,
    val auto: Boolean,
    private val onLink: (TagGattClient, Boolean) -> Unit,
) : BluetoothGattCallback() {
    private enum class State { CONNECTING, READY, DOWN }
    private class Outcome(val ok: Boolean, val value: ByteArray? = null)

    private val state = MutableStateFlow(State.CONNECTING)
    private val ops = Mutex()
    @Volatile private var gatt: BluetoothGatt? = null
    @Volatile private var op: CompletableDeferred<Outcome>? = null
    @Volatile private var closed = false

    val ready: Boolean get() = state.value == State.READY

    fun start(): Boolean {
        val adapter = app.getSystemService(BluetoothManager::class.java)?.adapter ?: return false
        val device = runCatching { adapter.getRemoteDevice(mac) }.getOrNull() ?: return false
        gatt = runCatching { device.connectGatt(app, auto, this, BluetoothDevice.TRANSPORT_LE) }.getOrNull()
        return gatt != null
    }

    /** true once connected with services discovered; false on timeout or (direct links) a failed connect. */
    suspend fun awaitReady(timeoutMs: Long): Boolean =
        withTimeoutOrNull(timeoutMs) { state.first { it == State.READY || (it == State.DOWN && !auto) || closed } } == State.READY

    fun services(): List<UUID> = runCatching { gatt?.services?.map { it.uuid } }.getOrNull().orEmpty()
    fun has(service: UUID): Boolean = runCatching { gatt?.getService(service) != null }.getOrDefault(false)

    /**
     * Writes [value]. [withResponse] false prefers Write Without Response (Immediate Alert only allows that) and
     * counts a write the stack accepted as done even when no callback follows.
     */
    suspend fun write(service: UUID, characteristic: UUID, value: ByteArray, withResponse: Boolean): Boolean = ops.withLock {
        val g = gatt?.takeIf { ready } ?: return@withLock false
        val c = g.getService(service)?.getCharacteristic(characteristic) ?: return@withLock false
        val p = c.properties
        val type = when {
            !withResponse && p and BluetoothGattCharacteristic.PROPERTY_WRITE_NO_RESPONSE != 0 -> BluetoothGattCharacteristic.WRITE_TYPE_NO_RESPONSE
            p and BluetoothGattCharacteristic.PROPERTY_WRITE != 0 -> BluetoothGattCharacteristic.WRITE_TYPE_DEFAULT
            else -> BluetoothGattCharacteristic.WRITE_TYPE_NO_RESPONSE
        }
        val done = CompletableDeferred<Outcome>().also { op = it }
        val started = runCatching {
            if (Build.VERSION.SDK_INT >= 33) g.writeCharacteristic(c, value, type) == BluetoothStatusCodes.SUCCESS
            else @Suppress("DEPRECATION") run {
                c.writeType = type
                c.value = value
                g.writeCharacteristic(c)
            }
        }.getOrDefault(false)
        val r = if (started) withTimeoutOrNull(OP_TIMEOUT_MS) { done.await() } else Outcome(false)
        op = null
        r?.ok ?: (type == BluetoothGattCharacteristic.WRITE_TYPE_NO_RESPONSE)
    }

    suspend fun read(service: UUID, characteristic: UUID): ByteArray? = ops.withLock {
        val g = gatt?.takeIf { ready } ?: return@withLock null
        val c = g.getService(service)?.getCharacteristic(characteristic) ?: return@withLock null
        val done = CompletableDeferred<Outcome>().also { op = it }
        val started = runCatching { g.readCharacteristic(c) }.getOrDefault(false)
        val r = if (started) withTimeoutOrNull(OP_TIMEOUT_MS) { done.await() } else null
        op = null
        r?.value?.takeIf { r.ok }
    }

    /** Ends the link; [notify] false = no [onLink] drop (a deliberate close, not the tag leaving). */
    fun close(notify: Boolean = true) {
        if (closed) return
        closed = true
        val wasReady = ready
        state.value = State.DOWN
        op?.complete(Outcome(false))
        runCatching { gatt?.disconnect() }
        runCatching { gatt?.close() }
        gatt = null
        if (wasReady && notify) onLink(this, false)
    }

    override fun onConnectionStateChange(g: BluetoothGatt, status: Int, newState: Int) {
        if (closed) return
        when (newState) {
            BluetoothProfile.STATE_CONNECTED -> if (!runCatching { g.discoverServices() }.getOrDefault(false)) g.disconnect()
            BluetoothProfile.STATE_DISCONNECTED -> {
                val wasReady = ready
                state.value = State.DOWN
                op?.complete(Outcome(false))
                if (wasReady) onLink(this, false)
                if (!auto) close() // a direct link ends here; an autoConnect one is re-established by the stack
                else state.value = State.CONNECTING
            }
        }
    }

    override fun onServicesDiscovered(g: BluetoothGatt, status: Int) {
        if (closed) return
        if (status != BluetoothGatt.GATT_SUCCESS) {
            g.disconnect()
            return
        }
        state.value = State.READY
        onLink(this, true)
    }

    override fun onCharacteristicWrite(g: BluetoothGatt, c: BluetoothGattCharacteristic, status: Int) {
        op?.complete(Outcome(status == BluetoothGatt.GATT_SUCCESS))
    }

    override fun onCharacteristicRead(g: BluetoothGatt, c: BluetoothGattCharacteristic, value: ByteArray, status: Int) {
        op?.complete(Outcome(status == BluetoothGatt.GATT_SUCCESS, value))
    }

    @Deprecated("Android 12L and older", ReplaceWith("onCharacteristicRead(g, c, value, status)"))
    @Suppress("DEPRECATION")
    override fun onCharacteristicRead(g: BluetoothGatt, c: BluetoothGattCharacteristic, status: Int) {
        if (Build.VERSION.SDK_INT < 33) op?.complete(Outcome(status == BluetoothGatt.GATT_SUCCESS, c.value))
    }

    private companion object {
        const val OP_TIMEOUT_MS = 4000L
    }
}
