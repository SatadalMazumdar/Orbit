// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.app.notes

import android.content.Context
import android.net.Uri
import android.provider.DocumentsContract
import dev.orbit.app.share.ShareActivity
import dev.orbit.shared.VaultImport
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/** What the user picked for a bulk import (docs/NOTES.md 3), as things [NotesVault] can upload. */
object NotesPicker {
    private class Doc(val uri: Uri, val name: String, val dir: Boolean, val size: Long)

    /** Picked or shared files; only content Orbit was really given (never its own files or the SMS / contacts providers). */
    fun files(context: Context, uris: List<Uri>): List<NotesVault.ImportItem> =
        uris.filter { ShareActivity.isForeignContent(context, it) }.map { uri ->
            val f = ShareActivity.outFile(context, uri)
            NotesVault.ImportItem(f.name, f.size, f.open)
        }

    /**
     * Every file under a picked folder (ACTION_OPEN_DOCUMENT_TREE) with its relative path, the folder's name first.
     * Hidden files and folders are left out. Null when the folder can't be read.
     */
    suspend fun folder(context: Context, tree: Uri): List<NotesVault.ImportItem>? = withContext(Dispatchers.IO) {
        if (!ShareActivity.isForeignContent(context, tree)) return@withContext null
        runCatching {
            val rootId = DocumentsContract.getTreeDocumentId(tree)
            val root = Doc(DocumentsContract.buildDocumentUriUsingTree(tree, rootId), name(context, tree, rootId), true, -1)
            VaultImport.walk(root, root.name, isDir = { it.dir }, name = { it.name }, children = { children(context, tree, it) })
                .map { f -> NotesVault.ImportItem(f.path, f.node.size) { runCatching { context.contentResolver.openInputStream(f.node.uri) }.getOrNull() } }
        }.getOrNull()
    }

    /** The first bytes of a picked file: is it really a .zip? */
    suspend fun isZip(context: Context, uri: Uri, name: String): Boolean = withContext(Dispatchers.IO) {
        val mime = runCatching { context.contentResolver.getType(uri) }.getOrNull()
        if (!VaultImport.isZip(name, mime)) return@withContext false
        val head = runCatching {
            context.contentResolver.openInputStream(uri)?.use { s -> ByteArray(4).let { b -> val n = s.read(b); if (n > 0) b.copyOf(n) else ByteArray(0) } }
        }.getOrNull() ?: return@withContext false
        VaultImport.isZip(name, mime, head)
    }

    private fun name(context: Context, tree: Uri, id: String): String {
        val uri = DocumentsContract.buildDocumentUriUsingTree(tree, id)
        val n = runCatching {
            context.contentResolver.query(uri, arrayOf(DocumentsContract.Document.COLUMN_DISPLAY_NAME), null, null, null)?.use { c ->
                if (c.moveToFirst() && !c.isNull(0)) c.getString(0) else null
            }
        }.getOrNull()
        return n?.takeIf { it.isNotBlank() } ?: id.substringAfterLast('/').substringAfterLast(':').ifBlank { "Folder" }
    }

    private fun children(context: Context, tree: Uri, parent: Doc): List<Doc> {
        val id = DocumentsContract.getDocumentId(parent.uri)
        val list = DocumentsContract.buildChildDocumentsUriUsingTree(tree, id)
        val cols = arrayOf(
            DocumentsContract.Document.COLUMN_DOCUMENT_ID, DocumentsContract.Document.COLUMN_DISPLAY_NAME,
            DocumentsContract.Document.COLUMN_MIME_TYPE, DocumentsContract.Document.COLUMN_SIZE,
        )
        val out = mutableListOf<Doc>()
        runCatching {
            context.contentResolver.query(list, cols, null, null, null)?.use { c ->
                while (c.moveToNext()) {
                    if (c.isNull(0) || c.isNull(1)) continue
                    val dir = !c.isNull(2) && c.getString(2) == DocumentsContract.Document.MIME_TYPE_DIR
                    out += Doc(DocumentsContract.buildDocumentUriUsingTree(tree, c.getString(0)), c.getString(1), dir, if (c.isNull(3)) -1 else c.getLong(3))
                }
            }
        }
        return out
    }
}
