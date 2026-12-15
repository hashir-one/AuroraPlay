package `in`.hxdev.auroraflix.data.update

import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test

class AppUpdateManagerTest {
    @Test
    fun compareAppVersionsHandlesSemverAndPrefixes() {
        assertTrue(AppUpdateMath.compareAppVersions("1.0.8", "1.0.7") > 0)
        assertTrue(AppUpdateMath.compareAppVersions("v1.1.0", "1.0.99") > 0)
        assertTrue(AppUpdateMath.compareAppVersions("2.0.0", "1.9.9") > 0)
        assertEquals(0, AppUpdateMath.compareAppVersions("v1.0.7", "1.0.7"))
        assertEquals(0, AppUpdateMath.compareAppVersions("1.0.7-beta1", "1.0.7"))
        assertTrue(AppUpdateMath.compareAppVersions("1.0.6", "1.0.7") < 0)
        assertEquals(0, AppUpdateMath.compareAppVersions("", "1.0.7"))
        assertEquals(0, AppUpdateMath.compareAppVersions("latest", "1.0.7"))
    }

    @Test
    fun resolveApkDownloadUrlAlignsServerHostAndAddsVersionQuery() {
        assertEquals(
            "https://oracle.hxdev.in/download/auroraplay.apk?v=1.0.8",
            AppUpdateMath.resolveApkDownloadUrl("https://oracle.hxdev.in/", "", "1.0.8"),
        )
        assertEquals(
            "https://192.168.1.50:8080/download/auroraplay.apk?v=1.0.8",
            AppUpdateMath.resolveApkDownloadUrl(
                "https://192.168.1.50:8080/",
                "https://oracle.hxdev.in/download/auroraflix.apk",
                "1.0.8",
            ),
        )
        assertEquals(
            "https://github.com/hxdev/releases/download/v1.0.8/AuroraPlay.apk?v=1.0.8",
            AppUpdateMath.resolveApkDownloadUrl(
                "https://oracle.hxdev.in",
                "https://github.com/hxdev/releases/download/v1.0.8/AuroraPlay.apk",
                "1.0.8",
            ),
        )
    }
}
