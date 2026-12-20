package lilt.internal.mobileupdate

import android.content.Intent
import android.net.Uri
import android.os.Build
import android.provider.Settings
import androidx.core.content.FileProvider
import dev.mygo.Native
import java.io.File
import java.io.FileNotFoundException

fun makeInstaller(): Installer = AndroidInstaller()

private class AndroidInstaller : Installer {
    private val context get() = Native.context

    override fun canInstall(): Boolean {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.O) {
            return true
        }
        return context.packageManager.canRequestPackageInstalls()
    }

    override fun openInstallPermission() {
        val launcher = Native.activity ?: context
        val intent = if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.O) {
            Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES, Uri.parse("package:" + context.packageName))
        } else {
            Intent(Settings.ACTION_SECURITY_SETTINGS)
        }
        intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        try {
            launcher.startActivity(intent)
        } catch (_: Exception) {
            val fallback = Intent(Settings.ACTION_SECURITY_SETTINGS).addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
            launcher.startActivity(fallback)
        }
    }

    override fun installAPK(path: String) {
        val file = File(path)
        if (!file.isFile) {
            throw FileNotFoundException("APK not found: $path")
        }
        if (!canInstall()) {
            throw MobileupdateException(
                MobileupdateError.INSTALL_PERMISSION,
                "install unknown apps permission required",
            )
        }
        val uri = FileProvider.getUriForFile(context, context.packageName + ".mygo.files", file)
        val intent = Intent(Intent.ACTION_VIEW)
            .setDataAndType(uri, "application/vnd.android.package-archive")
            .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION)
            .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK)
        (Native.activity ?: context).startActivity(intent)
    }
}
