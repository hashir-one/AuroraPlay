package `in`.hxdev.auroraflix.player

import android.content.Context
import android.net.wifi.WifiManager
import androidx.mediarouter.media.MediaControlIntent
import androidx.mediarouter.media.MediaRouteSelector
import androidx.mediarouter.media.MediaRouter
import java.net.DatagramPacket
import java.net.DatagramSocket
import java.net.InetAddress
import java.net.InetSocketAddress
import java.net.URL
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody

enum class CastProtocol {
    DLNA,
    GOOGLE_CAST,
}

data class CastTarget(
    val id: String,
    val name: String,
    val protocol: CastProtocol,
    val subtitle: String = "",
    val controlUrl: String = "",
    val serviceType: String = "urn:schemas-upnp-org:service:AVTransport:1",
)

/**
 * Discovers local Google Cast (MediaRouter) and DLNA / UPnP MediaRenderer devices
 * on Wi-Fi/LAN without crashing on non-GMS builds, and casts streams via AVTransport SOAP.
 */
class AuroraCastManager(context: Context) {
    private val appContext = context.applicationContext
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)
    private val http = OkHttpClient.Builder()
        .connectTimeout(4, TimeUnit.SECONDS)
        .readTimeout(6, TimeUnit.SECONDS)
        .build()

    private val _devices = MutableStateFlow<List<CastTarget>>(emptyList())
    val devices: StateFlow<List<CastTarget>> = _devices.asStateFlow()

    private val _scanning = MutableStateFlow(false)
    val scanning: StateFlow<Boolean> = _scanning.asStateFlow()

    private val _activeTarget = MutableStateFlow<CastTarget?>(null)
    val activeTarget: StateFlow<CastTarget?> = _activeTarget.asStateFlow()

    private val _statusMessage = MutableStateFlow<String?>(null)
    val statusMessage: StateFlow<String?> = _statusMessage.asStateFlow()

    fun discoverDevices() {
        if (_scanning.value) return
        _scanning.value = true
        _statusMessage.value = null
        scope.launch {
            val found = linkedMapOf<String, CastTarget>()

            // 1. Discover MediaRouter wireless / Cast routes safely on main thread
            withContext(Dispatchers.Main) {
                runCatching {
                    val router = MediaRouter.getInstance(appContext)
                    val selector = MediaRouteSelector.Builder()
                        .addControlCategory(MediaControlIntent.CATEGORY_REMOTE_PLAYBACK)
                        .build()
                    router.routes
                        .filter { !it.isDefault && it.matchesSelector(selector) }
                        .forEach { route ->
                            found[route.id] = CastTarget(
                                id = route.id,
                                name = route.name.orEmpty().ifBlank { "Wireless TV" },
                                protocol = CastProtocol.GOOGLE_CAST,
                                subtitle = route.description.orEmpty().ifBlank { "Google Cast Receiver" },
                            )
                        }
                }
            }

            // 2. Discover LAN UPnP / DLNA MediaRenderer devices via SSDP M-SEARCH
            val dlnaList = scanDlnaRenderers()
            dlnaList.forEach { dev -> found[dev.id] = dev }

            _devices.value = found.values.toList()
            _scanning.value = false
        }
    }

    private fun scanDlnaRenderers(): List<CastTarget> {
        val out = mutableListOf<CastTarget>()
        val wifi = appContext.getSystemService(Context.WIFI_SERVICE) as? WifiManager
        val mcastLock = runCatching {
            wifi?.createMulticastLock("aurora_ssdp")?.apply { setReferenceCounted(true); acquire() }
        }.getOrNull()

        val seenLocations = hashSetOf<String>()
        try {
            val msg = (
                "M-SEARCH * HTTP/1.1\r\n" +
                    "HOST: 239.255.255.250:1900\r\n" +
                    "MAN: \"ssdp:discover\"\r\n" +
                    "MX: 2\r\n" +
                    "ST: urn:schemas-upnp-org:device:MediaRenderer:1\r\n\r\n"
                ).toByteArray(Charsets.UTF_8)

            DatagramSocket(null).use { sock ->
                sock.reuseAddress = true
                sock.soTimeout = 1600
                sock.bind(InetSocketAddress(0))
                val addr = InetAddress.getByName("239.255.255.250")
                sock.send(DatagramPacket(msg, msg.size, addr, 1900))
                val buf = ByteArray(4096)
                val deadline = System.currentTimeMillis() + 2100L
                while (System.currentTimeMillis() < deadline) {
                    val pkt = DatagramPacket(buf, buf.size)
                    try {
                        sock.receive(pkt)
                    } catch (_: Throwable) {
                        break
                    }
                    val raw = String(pkt.data, 0, pkt.length, Charsets.UTF_8)
                    val loc = extractHeader(raw, "LOCATION")
                    if (loc.isNotBlank() && seenLocations.add(loc)) {
                        parseDlnaDescription(loc)?.let { out += it }
                    }
                }
            }
        } catch (_: Throwable) {
        } finally {
            runCatching { if (mcastLock?.isHeld == true) mcastLock.release() }
        }
        return out
    }

    private fun extractHeader(raw: String, name: String): String {
        val prefix = "$name:"
        return raw.lineSequence()
            .firstOrNull { it.trim().startsWith(prefix, ignoreCase = true) }
            ?.substringAfter(':')
            ?.trim()
            .orEmpty()
    }

    private fun parseDlnaDescription(locationUrl: String): CastTarget? {
        return runCatching {
            val req = Request.Builder().url(locationUrl).get().build()
            val xml = http.newCall(req).execute().use { resp ->
                if (!resp.isSuccessful) return@runCatching null
                resp.body?.string().orEmpty()
            }
            if (!xml.contains("AVTransport", ignoreCase = true)) return@runCatching null
            val friendly = Regex("<friendlyName>([^<]+)</friendlyName>", RegexOption.IGNORE_CASE)
                .find(xml)?.groupValues?.getOrNull(1)?.trim().orEmpty()
                .ifBlank { URL(locationUrl).host }

            val serviceBlock = Regex(
                "<service>.*?AVTransport.*?</service>",
                setOf(RegexOption.DOT_MATCHES_ALL, RegexOption.IGNORE_CASE),
            ).find(xml)?.value.orEmpty()
            val ctrlPath = Regex("<controlURL>([^<]+)</controlURL>", RegexOption.IGNORE_CASE)
                .find(serviceBlock)?.groupValues?.getOrNull(1)?.trim().orEmpty()
            if (ctrlPath.isBlank()) return@runCatching null

            val resolvedControl = URL(URL(locationUrl), ctrlPath).toString()
            CastTarget(
                id = "dlna:$locationUrl",
                name = friendly,
                protocol = CastProtocol.DLNA,
                subtitle = "DLNA / UPnP (${URL(locationUrl).host})",
                controlUrl = resolvedControl,
            )
        }.getOrNull()
    }

    fun castMedia(target: CastTarget, mediaUrl: String, title: String, subtitle: String = "") {
        scope.launch {
            if (target.protocol == CastProtocol.GOOGLE_CAST) {
                withContext(Dispatchers.Main) {
                    val selected = runCatching {
                        val router = MediaRouter.getInstance(appContext)
                        val route = router.routes.firstOrNull { it.id == target.id }
                        if (route != null) {
                            router.selectRoute(route)
                            true
                        } else {
                            false
                        }
                    }.getOrDefault(false)
                    if (selected) {
                        _activeTarget.value = target
                        _statusMessage.value = "Connected route: ${target.name}"
                    } else {
                        _statusMessage.value = "Google Cast receiver unavailable"
                    }
                }
                return@launch
            }

            val safeUrl = xmlEscape(mediaUrl)
            val safeTitle = xmlEscape(title.ifBlank { "AuroraPlay" })
            val didl = xmlEscape(
                """<DIDL-Lite xmlns="urn:schemas-upnp-org:metadata-1-0/DIDL-Lite/" xmlns:dc="http://purl.org/dc/elements/1.1/" xmlns:upnp="urn:schemas-upnp-org:metadata-1-0/upnp/"><item id="0" parentID="-1" restricted="1"><dc:title>$safeTitle</dc:title><upnp:class>object.item.videoItem</upnp:class><res protocolInfo="http-get:*:video/*:*">$safeUrl</res></item></DIDL-Lite>""",
            )
            val setUriBody = """<?xml version="1.0" encoding="utf-8"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body><u:SetAVTransportURI xmlns:u="${target.serviceType}"><InstanceID>0</InstanceID><CurrentURI>$safeUrl</CurrentURI><CurrentURIMetaData>$didl</CurrentURIMetaData></u:SetAVTransportURI></s:Body></s:Envelope>"""
            val playBody = """<?xml version="1.0" encoding="utf-8"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body><u:Play xmlns:u="${target.serviceType}"><InstanceID>0</InstanceID><Speed>1</Speed></u:Play></s:Body></s:Envelope>"""

            val okUri = postSoap(target.controlUrl, "${target.serviceType}#SetAVTransportURI", setUriBody)
            val okPlay = if (okUri) postSoap(target.controlUrl, "${target.serviceType}#Play", playBody) else false
            if (okPlay) {
                _activeTarget.value = target
                _statusMessage.value = "Casting to ${target.name}"
            } else {
                _statusMessage.value = "TV rejected stream or is unreachable"
            }
        }
    }

    fun stopCasting() {
        val cur = _activeTarget.value
        _activeTarget.value = null
        if (cur == null) return
        scope.launch {
            if (cur.protocol == CastProtocol.GOOGLE_CAST) {
                withContext(Dispatchers.Main) {
                    runCatching { MediaRouter.getInstance(appContext).unselect(MediaRouter.UNSELECT_REASON_STOPPED) }
                }
            } else {
                val stopBody = """<?xml version="1.0" encoding="utf-8"?><s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body><u:Stop xmlns:u="${cur.serviceType}"><InstanceID>0</InstanceID></u:Stop></s:Body></s:Envelope>"""
                postSoap(cur.controlUrl, "${cur.serviceType}#Stop", stopBody)
            }
            _statusMessage.value = "Stopped casting"
        }
    }

    private fun postSoap(controlUrl: String, action: String, soapXml: String): Boolean {
        return runCatching {
            val req = Request.Builder()
                .url(controlUrl)
                .header("SOAPACTION", "\"$action\"")
                .post(soapXml.toRequestBody("text/xml; charset=utf-8".toMediaType()))
                .build()
            http.newCall(req).execute().use { it.isSuccessful }
        }.getOrDefault(false)
    }

    private fun xmlEscape(s: String): String =
        s.replace("&", "&amp;")
            .replace("<", "&lt;")
            .replace(">", "&gt;")
            .replace("\"", "&quot;")
}
