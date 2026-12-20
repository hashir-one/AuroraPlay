package `in`.hxdev.auroraflix.music.player

import android.app.NotificationManager
import android.app.PendingIntent
import android.content.Context
import android.content.Intent
import androidx.annotation.OptIn
import androidx.core.app.ServiceCompat
import androidx.media3.common.AudioAttributes
import androidx.media3.common.C
import androidx.media3.common.ForwardingPlayer
import androidx.media3.common.Player
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.DefaultDataSource
import androidx.media3.datasource.okhttp.OkHttpDataSource
import androidx.media3.exoplayer.DefaultLoadControl
import androidx.media3.exoplayer.DefaultRenderersFactory
import androidx.media3.exoplayer.ExoPlayer
import androidx.media3.exoplayer.audio.AudioSink
import androidx.media3.exoplayer.audio.DefaultAudioSink
import androidx.media3.exoplayer.source.DefaultMediaSourceFactory
import androidx.media3.session.MediaSession
import androidx.media3.session.MediaSessionService
import `in`.hxdev.auroraflix.AuroraApplication
import `in`.hxdev.auroraflix.MainActivity
import java.util.concurrent.TimeUnit

/**
 * Shared runtime handle wiring ExoPlayer DSP/FFT processors and transport callbacks
 * seamlessly between AuroraMusicService and AppContainer's MusicPlaybackController.
 */
@OptIn(UnstableApi::class)
object AuroraMusicEngineBridge {
    val dspProcessor = AuroraMusicDspAudioProcessor()
    val fftProcessor = AuroraMusicFftAudioProcessor()

    @Volatile
    var onSkipNextFromSystem: (() -> Unit)? = null

    @Volatile
    var onSkipPrevFromSystem: (() -> Unit)? = null
}

/**
 * Foreground Media3 MediaSessionService delivering uninterrupted background music playback,
 * Bluetooth/lockscreen controls, audio-becoming-noisy handling, and in-pipeline EQ/FFT.
 */
@OptIn(UnstableApi::class)
class AuroraMusicService : MediaSessionService() {

    private var player: ExoPlayer? = null
    private var mediaSession: MediaSession? = null
    private var shuttingDown = false

    override fun onCreate() {
        super.onCreate()
        activeInstance = this
        shuttingDown = false
        val app = application as AuroraApplication
        val musicHttpClient = app.container.apiClient.streamClient.newBuilder()
            .callTimeout(0, TimeUnit.SECONDS)
            .readTimeout(25, TimeUnit.SECONDS)
            .addInterceptor { chain ->
                val orig = chain.request()
                val sess = app.container.authStorage.load()
                val serverBase = sess?.serverUrl?.trimEnd('/').orEmpty()
                val reqUrl = orig.url.toString()
                val isOwnServer = serverBase.isNotBlank() && reqUrl.startsWith(serverBase, ignoreCase = true)
                val req = if (isOwnServer && sess != null && orig.header("Authorization") == null) {
                    val pid = app.container.userPreferences.current.activeProfileId
                    orig.newBuilder()
                        .header("Authorization", "Bearer ${sess.token}")
                        .apply { if (pid > 0L) header("X-Profile-Id", pid.toString()) }
                        .build()
                } else {
                    orig
                }
                chain.proceed(req)
            }
            .build()
        val httpFactory = OkHttpDataSource.Factory(musicHttpClient)
        val dsFactory = DefaultDataSource.Factory(this, httpFactory)

        val renderersFactory = object : DefaultRenderersFactory(this) {
            override fun buildAudioSink(
                context: Context,
                enableFloatOutput: Boolean,
                enableAudioTrackPlaybackParams: Boolean,
            ): AudioSink {
                return DefaultAudioSink.Builder(context)
                    .setAudioProcessors(
                        arrayOf(
                            AuroraMusicEngineBridge.dspProcessor,
                            AuroraMusicEngineBridge.fftProcessor,
                        ),
                    )
                    .setEnableFloatOutput(enableFloatOutput)
                    .setEnableAudioTrackPlaybackParams(enableAudioTrackPlaybackParams)
                    .build()
            }
        }.setEnableDecoderFallback(true)

        val audioLoadControl = DefaultLoadControl.Builder()
            .setBufferDurationsMs(15_000, 60_000, 400, 1_000)
            .build()

        val exo = ExoPlayer.Builder(this, renderersFactory)
            .setLoadControl(audioLoadControl)
            .setMediaSourceFactory(DefaultMediaSourceFactory(dsFactory))
            .setAudioAttributes(
                AudioAttributes.Builder()
                    .setUsage(C.USAGE_MEDIA)
                    .setContentType(C.AUDIO_CONTENT_TYPE_MUSIC)
                    .build(),
                true,
            )
            .setHandleAudioBecomingNoisy(true)
            .setWakeMode(C.WAKE_MODE_NETWORK)
            .build()

        player = exo

        val forwardingPlayer = object : ForwardingPlayer(exo) {
            override fun getAvailableCommands(): Player.Commands =
                super.getAvailableCommands().buildUpon()
                    .add(Player.COMMAND_SEEK_TO_NEXT)
                    .add(Player.COMMAND_SEEK_TO_NEXT_MEDIA_ITEM)
                    .add(Player.COMMAND_SEEK_TO_PREVIOUS)
                    .add(Player.COMMAND_SEEK_TO_PREVIOUS_MEDIA_ITEM)
                    .build()

            override fun isCommandAvailable(command: Int): Boolean =
                when (command) {
                    Player.COMMAND_SEEK_TO_NEXT,
                    Player.COMMAND_SEEK_TO_NEXT_MEDIA_ITEM,
                    Player.COMMAND_SEEK_TO_PREVIOUS,
                    Player.COMMAND_SEEK_TO_PREVIOUS_MEDIA_ITEM,
                    -> true
                    else -> super.isCommandAvailable(command)
                }

            override fun seekToNext() {
                AuroraMusicEngineBridge.onSkipNextFromSystem?.invoke() ?: super.seekToNext()
            }

            override fun seekToNextMediaItem() {
                AuroraMusicEngineBridge.onSkipNextFromSystem?.invoke() ?: super.seekToNextMediaItem()
            }

            override fun seekToPrevious() {
                AuroraMusicEngineBridge.onSkipPrevFromSystem?.invoke() ?: super.seekToPrevious()
            }

            override fun seekToPreviousMediaItem() {
                AuroraMusicEngineBridge.onSkipPrevFromSystem?.invoke() ?: super.seekToPreviousMediaItem()
            }
        }

        val openAppIntent = Intent(this, MainActivity::class.java).apply {
            action = ACTION_OPEN_MUSIC_STAGE
            flags = Intent.FLAG_ACTIVITY_SINGLE_TOP or Intent.FLAG_ACTIVITY_CLEAR_TOP
        }
        val sessionActivity = PendingIntent.getActivity(
            this,
            1001,
            openAppIntent,
            PendingIntent.FLAG_UPDATE_CURRENT or PendingIntent.FLAG_IMMUTABLE,
        )

        mediaSession = MediaSession.Builder(this, forwardingPlayer)
            .setSessionActivity(sessionActivity)
            .build()
    }

    override fun onStartCommand(intent: Intent?, flags: Int, startId: Int): Int {
        if (intent?.action == ACTION_STOP_AND_EXIT) {
            shutdownImmediately()
            stopSelfResult(startId)
            return START_NOT_STICKY
        }
        return super.onStartCommand(intent, flags, startId)
    }

    override fun onGetSession(controllerInfo: MediaSession.ControllerInfo): MediaSession? = mediaSession

    override fun onTaskRemoved(rootIntent: Intent?) {
        val p = player
        if (p == null || !p.playWhenReady || p.playbackState == Player.STATE_ENDED) {
            shutdownImmediately()
        }
    }

    fun shutdownImmediately() {
        if (shuttingDown) return
        shuttingDown = true
        runCatching {
            player?.apply {
                playWhenReady = false
                stop()
                clearMediaItems()
                release()
            }
        }
        player = null
        runCatching { mediaSession?.release() }
        mediaSession = null
        runCatching { ServiceCompat.stopForeground(this, ServiceCompat.STOP_FOREGROUND_REMOVE) }
        runCatching {
            (getSystemService(Context.NOTIFICATION_SERVICE) as? NotificationManager)?.cancel(1001)
        }
        runCatching { stopSelf() }
    }

    override fun onDestroy() {
        if (activeInstance === this) {
            activeInstance = null
        }
        runCatching { ServiceCompat.stopForeground(this, ServiceCompat.STOP_FOREGROUND_REMOVE) }
        runCatching { player?.release() }
        runCatching { mediaSession?.release() }
        mediaSession = null
        player = null
        super.onDestroy()
    }

    companion object {
        const val ACTION_OPEN_MUSIC_STAGE = "in.hxdev.auroraflix.OPEN_MUSIC_STAGE"
        const val ACTION_STOP_AND_EXIT = "in.hxdev.auroraflix.STOP_AND_EXIT"

        @Volatile
        private var activeInstance: AuroraMusicService? = null

        fun stopIfRunning(context: Context) {
            activeInstance?.shutdownImmediately()
            runCatching { context.stopService(Intent(context, AuroraMusicService::class.java)) }
        }
    }
}
