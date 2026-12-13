package `in`.hxdev.auroraflix.di

import android.content.Context
import coil.ImageLoader
import coil.disk.DiskCache
import coil.memory.MemoryCache
import androidx.annotation.OptIn
import androidx.media3.common.C
import androidx.media3.common.util.UnstableApi
import androidx.media3.datasource.DataSource
import androidx.media3.datasource.DataSpec
import androidx.media3.datasource.TransferListener
import androidx.media3.datasource.okhttp.OkHttpDataSource
import `in`.hxdev.auroraflix.data.download.OfflineDownloadManager
import `in`.hxdev.auroraflix.data.local.AuthStorage
import `in`.hxdev.auroraflix.data.local.UserPreferences
import `in`.hxdev.auroraflix.data.remote.AuroraApiClient
import `in`.hxdev.auroraflix.data.update.AppUpdateManager
import `in`.hxdev.auroraflix.player.ClusterRangeDataSource
import `in`.hxdev.auroraflix.player.LiveChannelSessionStore
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.flow.SharedFlow

class AppContainer(context: Context) {
    private val appContext = context.applicationContext

    private val _unauthorizedEvents = MutableSharedFlow<Unit>(extraBufferCapacity = 1)
    val unauthorizedEvents: SharedFlow<Unit> = _unauthorizedEvents

    private var mirrorsListener: ((tier1: List<String>, overflow: List<String>) -> Unit)? = null

    val authStorage = AuthStorage(appContext)
    val userPreferences = UserPreferences(appContext)
    val apiClient = AuroraApiClient(
        authStorage = authStorage,
        userPreferences = userPreferences,
        onUnauthorized = { _unauthorizedEvents.tryEmit(Unit) },
        onMirrorsDiscovered = { tier1, overflow -> mirrorsListener?.invoke(tier1, overflow) },
    )

    val downloadManager = OfflineDownloadManager(
        context = appContext,
        streamClient = apiClient.streamClient,
        userPreferences = userPreferences,
    )

    val appUpdateManager = AppUpdateManager(
        appContext = appContext,
        apiClient = apiClient,
        userPreferences = userPreferences,
    )

    val mediaDataSourceFactory = ClusterRangeDataSource.Factory(apiClient.streamClient).also { factory ->
        mirrorsListener = { tier1, overflow -> factory.setTieredOrigins(tier1, overflow) }
    }

    val liveSessionStore = LiveChannelSessionStore()

    @OptIn(UnstableApi::class)
    fun createDynamicLiveDataSourceFactory(headersProvider: () -> Map<String, String>): DataSource.Factory {
        return DataSource.Factory {
            object : DataSource {
                private var delegate: OkHttpDataSource? = null
                private var listener: TransferListener? = null

                override fun addTransferListener(transferListener: TransferListener) {
                    listener = transferListener
                    delegate?.addTransferListener(transferListener)
                }

                override fun open(dataSpec: DataSpec): Long {
                    val factory = OkHttpDataSource.Factory(apiClient.liveOkHttpClient)
                        .setDefaultRequestProperties(headersProvider())
                    val ds = factory.createDataSource() as OkHttpDataSource
                    listener?.let { ds.addTransferListener(it) }
                    delegate = ds
                    return ds.open(dataSpec)
                }

                override fun read(buffer: ByteArray, offset: Int, length: Int): Int =
                    delegate?.read(buffer, offset, length) ?: C.RESULT_END_OF_INPUT

                override fun getUri() = delegate?.uri
                override fun getResponseHeaders() = delegate?.responseHeaders ?: emptyMap()
                override fun close() {
                    try {
                        delegate?.close()
                    } finally {
                        delegate = null
                    }
                }
            }
        }
    }

    val imageLoader: ImageLoader = ImageLoader.Builder(appContext)
        .okHttpClient(apiClient.apiClient)
        .crossfade(true)
        .memoryCache {
            MemoryCache.Builder(appContext)
                .maxSizePercent(0.06)
                .build()
        }
        .diskCache {
            DiskCache.Builder()
                .directory(appContext.cacheDir.resolve("poster_cache"))
                .maxSizeBytes(120L * 1024L * 1024L)
                .build()
        }
        .build()
}
