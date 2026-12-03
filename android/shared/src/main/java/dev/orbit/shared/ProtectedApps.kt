// SPDX-License-Identifier: GPL-3.0-or-later
package dev.orbit.shared

/**
 * Apps whose notifications a PC may never act on (PROTOCOL 19.6 `notification_dismiss`, PROTOCOL 47 buttons and
 * replies): banking, payments, wallets, crypto, authenticators and password managers. A curated list of common
 * packages first, then any package or app name containing one of [WORDS]. The phone adds system apps on top.
 */
object ProtectedApps {
    /** Well-known packages (exact). */
    val PACKAGES = setOf(
        // payments and wallets
        "com.phonepe.app", "com.google.android.apps.nbu.paisa.user", "com.google.android.apps.walletnfcrel",
        "net.one97.paytm", "in.org.npci.upiapp", "com.dreamplug.androidapp", "com.mobikwik_new",
        "com.paypal.android.p2pmobile", "com.venmo", "com.squareup.cash", "com.zellepay.zelle", "com.samsung.android.spay",
        "com.revolut.revolut", "co.uk.getmondo", "com.transferwise.android", "de.number26.android", "com.starlingbank.android",
        "com.klarna.android", "com.affirm.central",
        // banks and cards
        "com.chase.sig.android", "com.infonow.bofa", "com.wf.wellsfargomobile", "com.citi.citimobile", "com.usaa.mobile.android.usaa",
        "com.konylabs.capitalone", "com.americanexpress.android.acctsvcs.us", "com.americanexpress.android.acctsvcs.uk",
        "com.discoverfinancial.mobile", "com.barclays.android.barclaysmobilebanking", "com.grppl.android.shell.CMBlloydsTSB73",
        "uk.co.hsbc.hsbcukmobilebanking", "com.htsu.hsbcpersonalbanking", "com.rbs.mobile.android.natwest", "com.santander.app",
        "com.snapwork.hdfc", "com.csam.icici.bank.imobile", "com.sbi.lotusintouch", "com.axis.mobile",
        "com.msf.kbank.mobile", "com.bankofbaroda.mconnect",
        // crypto
        "com.coinbase.android", "com.binance.dev", "piuk.blockchain.android", "com.wallet.crypto.trustapp", "io.metamask",
        "com.kraken.invest.app",
        // authenticators and password managers
        "com.google.android.apps.authenticator2", "com.azure.authenticator", "com.authy.authy", "com.duosecurity.duomobile",
        "com.okta.android.auth", "com.yubico.yubioath", "com.lastpass.authenticator", "com.bitwarden.authenticator",
        "com.x8bit.bitwarden", "com.agilebits.onepassword", "com.lastpass.lpandroid", "com.dashlane",
        "com.callpod.android_apps.keeper", "keepass2android.keepass2android", "proton.android.pass", "me.proton.android.pass",
        "com.beemdevelopment.aegis", "org.fedorahosted.freeotp", "com.twofasapp",
        "com.google.android.gms", // "Is it you trying to sign in?" prompts
    )

    /** Package prefixes of banks and payment companies that ship several apps. */
    val PREFIXES = listOf(
        "com.chase.", "com.bankofamerica.", "com.wellsfargo.", "com.citi.", "com.capitalone.", "com.americanexpress.",
        "com.paypal.", "com.revolut.", "com.hsbc.", "com.barclays.", "com.santander.", "com.icicibank.", "com.hdfcbank.",
        "com.sbi.", "com.kotak.", "com.axisbank.", "com.binance.", "com.coinbase.", "com.okta.", "com.duosecurity.",
    )

    /** Words that mark an app by its package or name. */
    val WORDS = listOf(
        "bank", "auth", "authenticator", "otp", "2fa", "security", "secure", "wallet", "pay", "password", "vault",
        "keepass", "bitwarden", "1password", "lastpass", "dashlane", "keeper", "duo", "okta", "yubico", "finance", "credit",
    )

    /** [pkg] is on the list or a prefix, or [pkg] / [label] contain one of [WORDS] (case-insensitive). */
    fun byName(pkg: String, label: String? = null): Boolean {
        if (pkg in PACKAGES || PREFIXES.any { pkg.startsWith(it) }) return true
        val p = pkg.lowercase()
        val l = label?.lowercase().orEmpty()
        return WORDS.any { it in p || it in l }
    }
}
