package `in`.hxdev.auroraflix.music.data

import android.content.Context
import android.content.SharedPreferences
import `in`.hxdev.auroraflix.music.model.MusicResumeSnapshot
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.serialization.encodeToString
import kotlinx.serialization.json.Json

enum class MusicEqPreset(val id: String, val label: String, val gainsDb: List<Float>) {
    FLAT("flat", "Flat Studio", listOf(0f, 0f, 0f, 0f, 0f, 0f, 0f, 0f, 0f, 0f)),
    AURORA_DEEP_BASS("aurora-bass", "Aurora Deep Bass", listOf(6f, 5f, 3f, 1f, 0f, -1f, 1f, 2f, 3f, 2f)),
    BASS_BOOST("bass-boost", "Bass Boost", listOf(6f, 5f, 4f, 2f, 0f, 0f, 0f, 1f, 2f, 2f)),
    VOCAL("vocal", "Vocal & Lyrics", listOf(-2f, -1f, 0f, 2f, 4f, 4f, 3f, 1f, 0f, -1f)),
    NIGHT("night", "Late Night Warm", listOf(3f, 2f, 1f, 0f, 0f, -1f, -2f, -3f, -3f, -4f)),
    ELECTRONIC("electronic", "Electronic Prism", listOf(4f, 3f, 1f, 0f, -2f, 1f, 2f, 4f, 5f, 4f)),
    ACOUSTIC("acoustic", "Acoustic Air", listOf(2f, 1f, 1f, 0f, 1f, 2f, 3f, 3f, 2f, 2f)),
    RNB("rnb", "R&B Silk", listOf(3f, 4f, 2f, 0f, -1f, 1f, 2f, 1f, 2f, 3f)),
    WORKOUT("workout", "Workout Drive", listOf(5f, 4f, 2f, 0f, 1f, 2f, 3f, 4f, 4f, 3f)),
    ;

    companion object {
        val bandsHz = intArrayOf(31, 62, 125, 250, 500, 1000, 2000, 4000, 8000, 16000)
        val bandLabels = listOf("31", "62", "125", "250", "500", "1K", "2K", "4K", "8K", "16K")

        fun fromLabelOrId(value: String): MusicEqPreset? =
            entries.firstOrNull {
                it.id.equals(value, ignoreCase = true) || it.label.equals(value, ignoreCase = true)
            }
    }
}

data class MusicPreferencesState(
    val eqEnabled: Boolean = false,
    val eqPresetLabel: String = MusicEqPreset.FLAT.label,
    val eqBandsDb: List<Float> = MusicEqPreset.FLAT.gainsDb,
    val prevEqEnabled: Boolean = false,
    val prevEqPresetLabel: String = MusicEqPreset.FLAT.label,
    val prevEqBandsDb: List<Float> = MusicEqPreset.FLAT.gainsDb,
    val hasDeepBassSnapshot: Boolean = false,
    val bitrate: String = "320kbps",
    val preferProxy: Boolean = false,
    val playbackSpeed: Float = 1.0f,
    val autoplayRadio: Boolean = true,
) {
    val deepBassActive: Boolean
        get() = eqEnabled && eqPresetLabel == MusicEqPreset.AURORA_DEEP_BASS.label
}

class MusicPreferences(context: Context) {
    private val appContext = context.applicationContext
    private val prefs: SharedPreferences =
        appContext.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
    private val json = Json {
        ignoreUnknownKeys = true
        coerceInputValues = true
    }

    private var activeScopeKey: String = "anon_p0"

    private val _state = MutableStateFlow(MusicPreferencesState())
    val state: StateFlow<MusicPreferencesState> = _state.asStateFlow()

    val current: MusicPreferencesState
        get() = _state.value

    fun switchScope(username: String, profileId: Long) {
        val cleanUser = username.trim().lowercase().ifEmpty { "anon" }
        activeScopeKey = "${cleanUser}_p$profileId"
        _state.value = readStateForScope(activeScopeKey)
    }

    fun update(transform: (MusicPreferencesState) -> MusicPreferencesState) {
        val next = transform(_state.value)
        _state.value = next
        writeStateForScope(activeScopeKey, next)
    }

    fun loadResumeSnapshot(): MusicResumeSnapshot? {
        val raw = prefs.getString("resume_$activeScopeKey", null).orEmpty()
        if (raw.isBlank()) return null
        return runCatching { json.decodeFromString<MusicResumeSnapshot>(raw) }.getOrNull()
    }

    fun saveResumeSnapshot(snapshot: MusicResumeSnapshot?, commitSync: Boolean = false) {
        val key = "resume_$activeScopeKey"
        val editor = if (snapshot == null || snapshot.songId.isBlank()) {
            prefs.edit().remove(key)
        } else {
            val encoded = runCatching { json.encodeToString(snapshot) }.getOrNull() ?: return
            prefs.edit().putString(key, encoded)
        }
        if (commitSync) {
            editor.commit()
        } else {
            editor.apply()
        }
    }

    private fun readStateForScope(scope: String): MusicPreferencesState {
        val p = "cfg_${scope}_"
        val bandsRaw = prefs.getString("${p}eq_bands", null).orEmpty()
        val prevRaw = prefs.getString("${p}prev_eq_bands", null).orEmpty()
        return MusicPreferencesState(
            eqEnabled = prefs.getBoolean("${p}eq_enabled", false),
            eqPresetLabel = prefs.getString("${p}eq_preset", MusicEqPreset.FLAT.label).orEmpty()
                .ifBlank { MusicEqPreset.FLAT.label },
            eqBandsDb = decodeBands(bandsRaw),
            prevEqEnabled = prefs.getBoolean("${p}prev_eq_enabled", false),
            prevEqPresetLabel = prefs.getString("${p}prev_eq_preset", MusicEqPreset.FLAT.label).orEmpty()
                .ifBlank { MusicEqPreset.FLAT.label },
            prevEqBandsDb = decodeBands(prevRaw),
            hasDeepBassSnapshot = prefs.getBoolean("${p}has_bass_snap", false),
            bitrate = prefs.getString("${p}bitrate", "320kbps").orEmpty().ifBlank { "320kbps" },
            preferProxy = prefs.getBoolean("${p}prefer_proxy", false),
            playbackSpeed = prefs.getFloat("${p}speed", 1.0f).coerceIn(0.5f, 2.0f),
            autoplayRadio = prefs.getBoolean("${p}autoplay_radio", true),
        )
    }

    private fun writeStateForScope(scope: String, s: MusicPreferencesState) {
        val p = "cfg_${scope}_"
        prefs.edit()
            .putBoolean("${p}eq_enabled", s.eqEnabled)
            .putString("${p}eq_preset", s.eqPresetLabel)
            .putString("${p}eq_bands", s.eqBandsDb.joinToString(","))
            .putBoolean("${p}prev_eq_enabled", s.prevEqEnabled)
            .putString("${p}prev_eq_preset", s.prevEqPresetLabel)
            .putString("${p}prev_eq_bands", s.prevEqBandsDb.joinToString(","))
            .putBoolean("${p}has_bass_snap", s.hasDeepBassSnapshot)
            .putString("${p}bitrate", s.bitrate)
            .putBoolean("${p}prefer_proxy", s.preferProxy)
            .putFloat("${p}speed", s.playbackSpeed)
            .putBoolean("${p}autoplay_radio", s.autoplayRadio)
            .apply()
    }

    private fun decodeBands(csv: String): List<Float> {
        if (csv.isBlank()) return MusicEqPreset.FLAT.gainsDb
        val parsed = csv.split(",").mapNotNull { it.trim().toFloatOrNull()?.coerceIn(-12f, 12f) }
        if (parsed.size != 10) return MusicEqPreset.FLAT.gainsDb
        return parsed
    }

    companion object {
        private const val PREFS_NAME = "aurora_music_prefs_v1"
    }
}
