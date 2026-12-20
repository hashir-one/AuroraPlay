package `in`.hxdev.auroraflix.player

import android.net.Uri
import android.os.Build
import `in`.hxdev.auroraflix.data.local.AuthStorage
import `in`.hxdev.auroraflix.data.local.UserPreferences
import `in`.hxdev.auroraflix.data.model.HandoffDeviceDto
import `in`.hxdev.auroraflix.data.model.HandoffEnvelopeDto
import `in`.hxdev.auroraflix.data.model.HandoffEventDto
import `in`.hxdev.auroraflix.data.model.WatchPartyEventDto
import `in`.hxdev.auroraflix.data.model.WatchPartyRoomDto
import `in`.hxdev.auroraflix.data.remote.AuroraApiClient
import java.util.UUID
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.SupervisorJob
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.SharedFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asSharedFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch
import okhttp3.Response
import okhttp3.WebSocket
import okhttp3.WebSocketListener
import org.json.JSONObject

class RealtimeSyncManager(
    private val apiClient: AuroraApiClient,
    private val authStorage: AuthStorage,
    private val userPreferences: UserPreferences,
) {
    private val scope = CoroutineScope(SupervisorJob() + Dispatchers.IO)

    val deviceId: String = "and-" + UUID.randomUUID().toString().replace("-", "").take(10)
    val deviceName: String = "Android (${Build.MODEL.ifBlank { "Device" }.take(24)})"

    private val _pendingHandoff = MutableStateFlow<HandoffEnvelopeDto?>(null)
    val pendingHandoff: StateFlow<HandoffEnvelopeDto?> = _pendingHandoff.asStateFlow()

    private val _handoffDevices = MutableStateFlow<List<HandoffDeviceDto>>(emptyList())
    val handoffDevices: StateFlow<List<HandoffDeviceDto>> = _handoffDevices.asStateFlow()

    private val _partyRoom = MutableStateFlow<WatchPartyRoomDto?>(null)
    val partyRoom: StateFlow<WatchPartyRoomDto?> = _partyRoom.asStateFlow()

    private val _partyBusy = MutableStateFlow(false)
    val partyBusy: StateFlow<Boolean> = _partyBusy.asStateFlow()

    private val _remoteSyncEvents = MutableSharedFlow<WatchPartyRoomDto>(extraBufferCapacity = 16)
    val remoteSyncEvents: SharedFlow<WatchPartyRoomDto> = _remoteSyncEvents.asSharedFlow()

    private val _toastEvents = MutableSharedFlow<String>(extraBufferCapacity = 12)
    val toastEvents: SharedFlow<String> = _toastEvents.asSharedFlow()

    private var handoffActive = false
    private var handoffWs: WebSocket? = null
    private var handoffRetryJob: Job? = null
    private var handoffRetryMs = 1500L
    private var dismissedHandoffId = ""

    private var partyCodeActive = ""
    private var partyWs: WebSocket? = null
    private var partyRetryJob: Job? = null
    private var partyRetryMs = 1500L

    @Volatile
    private var remoteApplySuppressUntilMs = 0L

    private fun senderDisplay(): String =
        userPreferences.current.activeProfileName.ifBlank { "Android User" }

    fun startHandoffMonitor() {
        val sess = authStorage.load()
        if (sess == null || !sess.isValid) return
        if (handoffActive) return
        handoffActive = true
        handoffRetryMs = 1500L
        scope.launch {
            apiClient.getHandoff().onSuccess { st ->
                _handoffDevices.value = st.devices
                applyPendingHandoff(st.pending)
            }
        }
        connectHandoffWs()
    }

    fun stopHandoffMonitor() {
        handoffActive = false
        handoffRetryJob?.cancel()
        handoffWs?.close(1000, "logout")
        handoffWs = null
        _pendingHandoff.value = null
        _handoffDevices.value = emptyList()
    }

    private fun connectHandoffWs() {
        if (!handoffActive) return
        handoffWs?.close(1000, "reconnect")
        val path = "/api/app/handoff/ws?device_id=${Uri.encode(deviceId)}&device_name=${Uri.encode(deviceName)}&platform=android"
        val req = apiClient.buildAuthedWsRequest(path) ?: return
        handoffWs = apiClient.apiClient.newWebSocket(
            req,
            object : WebSocketListener() {
                override fun onOpen(webSocket: WebSocket, response: Response) {
                    handoffRetryMs = 1500L
                }

                override fun onMessage(webSocket: WebSocket, text: String) {
                    val ev = runCatching { apiClient.json.decodeFromString<HandoffEventDto>(text) }.getOrNull() ?: return
                    _handoffDevices.value = ev.devices
                    if (ev.type == "handoff_cleared") {
                        _pendingHandoff.value = null
                    } else {
                        applyPendingHandoff(ev.pending)
                    }
                }

                override fun onClosed(webSocket: WebSocket, code: Int, reason: String) {
                    scheduleHandoffReconnect()
                }

                override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                    scheduleHandoffReconnect()
                }
            },
        )
    }

    private fun scheduleHandoffReconnect() {
        if (!handoffActive) return
        handoffRetryJob?.cancel()
        val delayMs = handoffRetryMs
        handoffRetryMs = (handoffRetryMs * 2L).coerceAtMost(15_000L)
        handoffRetryJob = scope.launch {
            delay(delayMs)
            connectHandoffWs()
        }
    }

    private fun applyPendingHandoff(env: HandoffEnvelopeDto?) {
        if (env == null || env.id.isBlank() || env.id == dismissedHandoffId || env.sourceDevice == deviceName) {
            _pendingHandoff.value = null
            return
        }
        if (env.targetDeviceId.isNotBlank() && env.targetDeviceId != deviceId) {
            return
        }
        _pendingHandoff.value = env
    }

    fun sendHandoff(
        kind: String,
        title: String,
        subtitle: String = "",
        titleId: Long = 0L,
        msgId: Int = 0,
        songId: String = "",
        liveChannelId: String = "",
        streamUrl: String = "",
        coverUrl: String = "",
        positionMs: Long = 0L,
        queueSongIds: List<String> = emptyList(),
    ) {
        scope.launch {
            apiClient.postHandoff(
                sourceDevice = deviceName,
                kind = kind,
                title = title,
                subtitle = subtitle,
                titleId = titleId,
                msgId = msgId,
                songId = songId,
                liveChannelId = liveChannelId,
                streamUrl = streamUrl,
                coverUrl = coverUrl,
                positionMs = positionMs,
                queueSongIds = queueSongIds,
            ).fold(
                onSuccess = { _toastEvents.tryEmit("Sent \"$title\" to your other devices") },
                onFailure = { _toastEvents.tryEmit(it.message ?: "Handoff failed") },
            )
        }
    }

    fun consumeOrDismissHandoff() {
        _pendingHandoff.value?.let { dismissedHandoffId = it.id }
        _pendingHandoff.value = null
        handoffWs?.send("""{"action":"ack"}""")
        scope.launch { apiClient.deleteHandoff() }
    }

    fun hostWatchParty(
        title: String,
        titleId: Long,
        streamUrl: String,
        mediaType: String,
        positionMs: Long,
        playing: Boolean,
    ) {
        if (_partyBusy.value) return
        _partyBusy.value = true
        scope.launch {
            apiClient.createWatchParty(title, titleId, streamUrl, mediaType, deviceId, positionMs, playing)
                .fold(
                    onSuccess = { res ->
                        _partyBusy.value = false
                        val room = res.room
                        if (room != null && room.code.isNotBlank()) {
                            partyCodeActive = room.code
                            _partyRoom.value = room
                            partyRetryMs = 1500L
                            connectPartyWs()
                            _toastEvents.tryEmit("Watch Party ${room.code} ready")
                        }
                    },
                    onFailure = { err ->
                        _partyBusy.value = false
                        _toastEvents.tryEmit(err.message ?: "Failed creating Watch Party")
                    },
                )
        }
    }

    fun joinWatchParty(rawCode: String) {
        val code = rawCode.trim().uppercase()
        if (code.isBlank() || _partyBusy.value) return
        _partyBusy.value = true
        scope.launch {
            apiClient.getWatchParty(code).fold(
                onSuccess = { res ->
                    _partyBusy.value = false
                    val room = res.room
                    if (room != null) {
                        partyCodeActive = code
                        _partyRoom.value = room
                        partyRetryMs = 1500L
                        remoteApplySuppressUntilMs = System.currentTimeMillis() + 900L
                        _remoteSyncEvents.tryEmit(room)
                        connectPartyWs()
                        _toastEvents.tryEmit("Joined Watch Party $code")
                    }
                },
                onFailure = { err ->
                    _partyBusy.value = false
                    _toastEvents.tryEmit(err.message ?: "Room not found")
                },
            )
        }
    }

    fun leaveWatchParty() {
        partyCodeActive = ""
        partyRetryJob?.cancel()
        partyWs?.close(1000, "leave")
        partyWs = null
        _partyRoom.value = null
    }

    fun sendPartyControl(action: String, positionMs: Long, playing: Boolean, speed: Double = 1.0) {
        val code = partyCodeActive
        if (code.isBlank()) return
        if (action != "seek" && System.currentTimeMillis() < remoteApplySuppressUntilMs) return
        val ws = partyWs
        val payload = JSONObject().apply {
            put("client_id", deviceId)
            put("sender_name", senderDisplay())
            put("action", action)
            put("position_ms", positionMs.coerceAtLeast(0L))
            put("playing", playing)
            put("speed", speed)
        }.toString()
        if (ws != null && ws.send(payload)) return
        scope.launch {
            apiClient.sendPartyControl(code, deviceId, senderDisplay(), action, positionMs, playing, speed)
        }
    }

    fun sendPartyChat(message: String) {
        val code = partyCodeActive
        val clean = message.trim()
        if (code.isBlank() || clean.isBlank()) return
        val payload = JSONObject().apply {
            put("client_id", deviceId)
            put("sender_name", senderDisplay())
            put("action", "chat")
            put("message", clean)
        }.toString()
        if (partyWs?.send(payload) == true) return
        scope.launch {
            apiClient.sendPartyControl(code, deviceId, senderDisplay(), "chat", message = clean)
        }
    }

    private fun connectPartyWs() {
        val code = partyCodeActive
        if (code.isBlank()) return
        partyWs?.close(1000, "reconnect")
        val path = "/api/app/party/${Uri.encode(code)}/ws?client_id=${Uri.encode(deviceId)}&name=${Uri.encode(senderDisplay())}"
        val req = apiClient.buildAuthedWsRequest(path) ?: return
        partyWs = apiClient.apiClient.newWebSocket(
            req,
            object : WebSocketListener() {
                override fun onOpen(webSocket: WebSocket, response: Response) {
                    partyRetryMs = 1500L
                }

                override fun onMessage(webSocket: WebSocket, text: String) {
                    val ev = runCatching { apiClient.json.decodeFromString<WatchPartyEventDto>(text) }.getOrNull() ?: return
                    ev.room?.let { room ->
                        _partyRoom.value = room
                        if (ev.type == "state" && ev.senderClientId != deviceId) {
                            remoteApplySuppressUntilMs = System.currentTimeMillis() + 900L
                            _remoteSyncEvents.tryEmit(room)
                        }
                    }
                }

                override fun onClosed(webSocket: WebSocket, codeInt: Int, reason: String) {
                    schedulePartyReconnect()
                }

                override fun onFailure(webSocket: WebSocket, t: Throwable, response: Response?) {
                    schedulePartyReconnect()
                }
            },
        )
    }

    private fun schedulePartyReconnect() {
        if (partyCodeActive.isBlank()) return
        partyRetryJob?.cancel()
        val delayMs = partyRetryMs
        partyRetryMs = (partyRetryMs * 2L).coerceAtMost(15_000L)
        partyRetryJob = scope.launch {
            delay(delayMs)
            connectPartyWs()
        }
    }
}
