#include "core/AppConfigStore.hpp"

#include <QDir>
#include <QFile>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QSaveFile>
#include <QStandardPaths>
#include <QUrl>

AppConfigStore::AppConfigStore(const QString& customDir, QObject* parent) : QObject(parent) {
    if (!customDir.trimmed().isEmpty()) {
        m_dir = QDir::cleanPath(customDir.trimmed());
    } else {
        m_dir = QStandardPaths::writableLocation(QStandardPaths::AppLocalDataLocation);
        if (m_dir.isEmpty()) {
            m_dir = QDir::homePath() + QStringLiteral("/.auroraplay-desktop");
        }
    }
    QDir().mkpath(m_dir);
    QDir().mkpath(thumbCacheDir());

    m_downloadDir = QStandardPaths::writableLocation(QStandardPaths::MoviesLocation);
    if (m_downloadDir.isEmpty()) {
        m_downloadDir = QDir::homePath() + QStringLiteral("/Videos");
    }
    m_downloadDir = QDir::cleanPath(m_downloadDir + QStringLiteral("/AuroraPlay"));

    QString musicLoc = QStandardPaths::writableLocation(QStandardPaths::MusicLocation);
    if (musicLoc.isEmpty()) {
        musicLoc = QDir::homePath() + QStringLiteral("/Music");
    }
    m_defaultMp3ExportDir = QDir::cleanPath(musicLoc + QStringLiteral("/AuroraPlay"));
    m_mp3ExportDir = m_defaultMp3ExportDir;
    load();

    m_saveTimer.setSingleShot(true);
    m_saveTimer.setInterval(350);
    connect(&m_saveTimer, &QTimer::timeout, this, &AppConfigStore::flushSave);
}

AppConfigStore::~AppConfigStore() {
    flushSave();
}

QString AppConfigStore::configPath() const {
    return QDir(m_dir).filePath(QStringLiteral("config.json"));
}

QString AppConfigStore::downloadsStatePath() const {
    return QDir(m_dir).filePath(QStringLiteral("downloads.json"));
}

QString AppConfigStore::thumbCacheDir() const {
    return QDir(m_dir).filePath(QStringLiteral("thumbs"));
}

QString AppConfigStore::normalizeBaseUrl(const QString& raw) {
    QString s = raw.trimmed();
    while (s.endsWith('/')) {
        s.chop(1);
    }
    if (s.isEmpty()) {
        return QStringLiteral("https://oracle.hxdev.in");
    }
    if (!s.startsWith(QStringLiteral("http://"), Qt::CaseInsensitive) &&
        !s.startsWith(QStringLiteral("https://"), Qt::CaseInsensitive)) {
        s.prepend(QStringLiteral("https://"));
    }
    const QUrl u(s);
    if (!u.isValid() || u.host().isEmpty()) {
        return QStringLiteral("https://oracle.hxdev.in");
    }
    return s;
}

void AppConfigStore::setServerUrl(const QString& /*url*/) {
    // Cluster server URL is pinned like Android BuildConfig.DEFAULT_SERVER_URL.
    if (m_serverUrl != fixedServerUrl()) {
        m_serverUrl = fixedServerUrl();
        flushSave();
    }
}

void AppConfigStore::setAuthToken(const QString& token) {
    if (m_authToken != token) {
        m_authToken = token;
        m_dirty = true;
        flushSave();
    }
}

void AppConfigStore::setUsername(const QString& username) {
    if (m_username != username) {
        m_username = username;
        scheduleSave();
    }
}

void AppConfigStore::setDisplayName(const QString& displayName) {
    if (m_displayName != displayName) {
        m_displayName = displayName;
        scheduleSave();
    }
}

void AppConfigStore::setBrandName(const QString& brandName) {
    const QString trimmed = brandName.trimmed();
    if (!trimmed.isEmpty() && m_brandName != trimmed) {
        m_brandName = trimmed;
        scheduleSave();
    }
}

void AppConfigStore::setActiveProfileId(int profileId) {
    if (m_activeProfileId != profileId) {
        m_activeProfileId = profileId;
        m_dirty = true;
        flushSave();
    }
}

void AppConfigStore::setThemeMode(const QString& mode) {
    const QString norm = (mode == QStringLiteral("dark")) ? QStringLiteral("dark") : QStringLiteral("light");
    if (m_themeMode != norm) {
        m_themeMode = norm;
        scheduleSave();
    }
}

void AppConfigStore::setDownloadDir(const QString& dir) {
    const QString clean = QDir::cleanPath(dir.trimmed());
    if (!clean.isEmpty() && m_downloadDir != clean) {
        m_downloadDir = clean;
        QDir().mkpath(m_downloadDir);
        m_dirty = true;
        flushSave();
    }
}

void AppConfigStore::setPlayerEngine(const QString& engine) {
    const QString norm = (engine == QStringLiteral("vlc")) ? QStringLiteral("vlc") : QStringLiteral("mpv");
    if (m_playerEngine != norm) {
        m_playerEngine = norm;
        m_dirty = true;
        flushSave();
    }
}

void AppConfigStore::setMultiServerMode(const QString& mode) {
    const QString lower = mode.trimmed().toLower();
    QString norm = QStringLiteral("balanced");
    if (lower == QStringLiteral("turbo") || lower == QStringLiteral("single") || lower == QStringLiteral("balanced")) {
        norm = lower;
    }
    if (m_multiServerMode != norm) {
        m_multiServerMode = norm;
        m_dirty = true;
        flushSave();
    }
}

void AppConfigStore::setVolume(double v) {
    const double clamped = qBound(0.0, v, 150.0);
    if (!qFuzzyCompare(m_volume, clamped)) {
        m_volume = clamped;
        scheduleSave();
    }
}

void AppConfigStore::setPrefAudioLang(const QString& lang) {
    const QString norm = lang.trimmed().toLower();
    if (m_prefAudioLang != norm) {
        m_prefAudioLang = norm;
        scheduleSave();
    }
}

void AppConfigStore::setPrefSubtitleLang(const QString& lang) {
    const QString norm = lang.trimmed().toLower();
    if (m_prefSubtitleLang != norm) {
        m_prefSubtitleLang = norm;
        scheduleSave();
    }
}

void AppConfigStore::setMp3ExportDir(const QString& dir) {
    const QString clean = QDir::cleanPath(dir.trimmed());
    if (!clean.isEmpty() && m_mp3ExportDir != clean) {
        m_mp3ExportDir = clean;
        m_dirty = true;
        flushSave();
    }
}

void AppConfigStore::setMp3SavedFolders(const QStringList& folders) {
    QStringList norm;
    for (const QString& f : folders) {
        const QString clean = QDir::cleanPath(f.trimmed());
        if (!clean.isEmpty() && !norm.contains(clean, Qt::CaseInsensitive)) {
            norm.append(clean);
            if (norm.size() >= 6) break;
        }
    }
    if (m_mp3SavedFolders != norm) {
        m_mp3SavedFolders = norm;
        m_dirty = true;
        flushSave();
    }
}

void AppConfigStore::setMp3Bitrate(int kbps) {
    const int norm = (kbps == 128 || kbps == 192 || kbps == 320) ? kbps : 320;
    if (m_mp3Bitrate != norm) {
        m_mp3Bitrate = norm;
        scheduleSave();
    }
}

void AppConfigStore::setMp3EmbedArt(bool enabled) {
    if (m_mp3EmbedArt != enabled) {
        m_mp3EmbedArt = enabled;
        scheduleSave();
    }
}

void AppConfigStore::setMp3CarStereoMode(bool enabled) {
    if (m_mp3CarStereoMode != enabled) {
        m_mp3CarStereoMode = enabled;
        scheduleSave();
    }
}

void AppConfigStore::setMp3FolderLayout(const QString& layout) {
    const QString norm = (layout.trimmed().toLower() == QStringLiteral("flat"))
                             ? QStringLiteral("flat")
                             : QStringLiteral("collection");
    if (m_mp3FolderLayout != norm) {
        m_mp3FolderLayout = norm;
        scheduleSave();
    }
}

void AppConfigStore::setMp3PrefixTrackNumber(bool enabled) {
    if (m_mp3PrefixTrackNumber != enabled) {
        m_mp3PrefixTrackNumber = enabled;
        scheduleSave();
    }
}

void AppConfigStore::setMp3WriteM3u(bool enabled) {
    if (m_mp3WriteM3u != enabled) {
        m_mp3WriteM3u = enabled;
        scheduleSave();
    }
}

void AppConfigStore::setMp3SkipExisting(bool enabled) {
    if (m_mp3SkipExisting != enabled) {
        m_mp3SkipExisting = enabled;
        scheduleSave();
    }
}

void AppConfigStore::setMp3SkipDuplicates(bool enabled) {
    if (m_mp3SkipDuplicates != enabled) {
        m_mp3SkipDuplicates = enabled;
        scheduleSave();
    }
}

void AppConfigStore::setMp3ContinueNumbering(bool enabled) {
    if (m_mp3ContinueNumbering != enabled) {
        m_mp3ContinueNumbering = enabled;
        scheduleSave();
    }
}

void AppConfigStore::setMp3StudioAutoDl(bool enabled) {
    if (m_mp3StudioAutoDl != enabled) {
        m_mp3StudioAutoDl = enabled;
        scheduleSave();
    }
}

void AppConfigStore::setPersonalRoutingMode(const QString& mode) {
    QString norm = mode.trimmed().toLower();
    if (norm != QStringLiteral("strict") && norm != QStringLiteral("server")) {
        norm = QStringLiteral("auto");
    }
    if (m_personalRoutingMode != norm) {
        m_personalRoutingMode = norm;
        scheduleSave();
    }
}

void AppConfigStore::setPersonalChannelId(qint64 id) {
    if (m_personalChannelId != id) {
        m_personalChannelId = id;
        m_dirty = true;
        flushSave();
    }
}

void AppConfigStore::setPersonalChannelTitle(const QString& title) {
    const QString t = title.trimmed();
    if (m_personalChannelTitle != t) {
        m_personalChannelTitle = t;
        scheduleSave();
    }
}

void AppConfigStore::setPersonalApiIdOverride(int apiId) {
    const int clean = apiId > 0 ? apiId : 0;
    if (m_personalApiIdOverride != clean) {
        m_personalApiIdOverride = clean;
        m_dirty = true;
        flushSave();
    }
}

void AppConfigStore::setPersonalPinnedMsgId(int msgId) {
    const int clean = msgId > 0 ? msgId : 0;
    if (m_personalPinnedMsgId != clean) {
        m_personalPinnedMsgId = clean;
        scheduleSave();
    }
}

void AppConfigStore::setPersonalPendingBots(int remaining, int target, qint64 nextAtUnix, const QString& reason) {
    const int rem = qMax(0, remaining);
    const int tgt = qMax(0, target);
    const qint64 nextAt = qMax<qint64>(0, nextAtUnix);
    const QString cleanReason = reason.trimmed();
    if (m_personalPendingBotsRemaining != rem ||
        m_personalPendingBotsTarget != tgt ||
        m_personalPendingBotsNextAt != nextAt ||
        m_personalPendingBotsReason != cleanReason) {
        m_personalPendingBotsRemaining = rem;
        m_personalPendingBotsTarget = tgt;
        m_personalPendingBotsNextAt = nextAt;
        m_personalPendingBotsReason = cleanReason;
        m_dirty = true;
        flushSave();
    }
}

void AppConfigStore::clearPersonalPendingBots() {
    setPersonalPendingBots(0, 0, 0, QString());
}

void AppConfigStore::setDriveEnabled(bool enabled) {
    if (m_driveEnabled != enabled) {
        m_driveEnabled = enabled;
        m_dirty = true;
        flushSave();
    }
}

void AppConfigStore::setDriveChannelId(qint64 id) {
    if (m_driveChannelId != id) {
        m_driveChannelId = id;
        m_dirty = true;
        flushSave();
    }
}

void AppConfigStore::setDriveChannelTitle(const QString& title) {
    const QString t = title.trimmed();
    if (m_driveChannelTitle != t) {
        m_driveChannelTitle = t;
        scheduleSave();
    }
}

void AppConfigStore::setDriveLetter(const QString& letter) {
    QString l = letter.trimmed().toUpper();
    l.remove(QLatin1Char(':')).remove(QLatin1Char('\\'));
    if (l.size() != 1 || l[0] < QLatin1Char('G') || l[0] > QLatin1Char('Z')) {
        l = QStringLiteral("Z");
    }
    if (m_driveLetter != l) {
        m_driveLetter = l;
        scheduleSave();
    }
}

void AppConfigStore::setDriveCacheCapGb(int gb) {
    const int c = qBound(2, gb, 20);
    if (m_driveCacheCapGb != c) {
        m_driveCacheCapGb = c;
        scheduleSave();
    }
}

void AppConfigStore::setDriveExposeBranchesRo(bool on) {
    if (m_driveExposeBranchesRo != on) {
        m_driveExposeBranchesRo = on;
        scheduleSave();
    }
}

void AppConfigStore::setDriveSplitForSpeed(bool on) {
    if (m_driveSplitForSpeed != on) {
        m_driveSplitForSpeed = on;
        scheduleSave();
    }
}

void AppConfigStore::setDriveDebounceSec(int sec) {
    const int c = qBound(5, sec, 10);
    if (m_driveDebounceSec != c) {
        m_driveDebounceSec = c;
        scheduleSave();
    }
}

void AppConfigStore::setDriveAutoMount(bool on) {
    if (m_driveAutoMount != on) {
        m_driveAutoMount = on;
        scheduleSave();
    }
}

void AppConfigStore::setSpotifyClientId(const QString& id) {
    const QString trimmed = id.trimmed();
    if (m_spotifyClientId != trimmed) {
        m_spotifyClientId = trimmed;
        m_dirty = true;
        flushSave();
    }
}

void AppConfigStore::setSpotifyClientSecret(const QString& secret) {
    const QString trimmed = secret.trimmed();
    if (m_spotifyClientSecret != trimmed) {
        m_spotifyClientSecret = trimmed;
        m_dirty = true;
        flushSave();
    }
}

void AppConfigStore::setSpotifyTokens(const QString& accessToken, const QString& refreshToken, qint64 expiresAtMs) {
    m_spotifyAccessToken = accessToken;
    if (!refreshToken.isEmpty()) m_spotifyRefreshToken = refreshToken;
    m_spotifyExpiresAtMs = expiresAtMs;
    m_dirty = true;
    flushSave();
}

void AppConfigStore::clearSpotifyCredentials(bool keepClientId) {
    if (!keepClientId) m_spotifyClientId.clear();
    m_spotifyClientSecret.clear();
    m_spotifyAccessToken.clear();
    m_spotifyRefreshToken.clear();
    m_spotifyExpiresAtMs = 0;
    m_dirty = true;
    flushSave();
}

void AppConfigStore::clearSession() {
    m_authToken.clear();
    m_username.clear();
    m_displayName.clear();
    m_activeProfileId = 0;
    m_dirty = true;
    flushSave();
}

void AppConfigStore::scheduleSave() {
    m_dirty = true;
    m_saveTimer.start();
}

void AppConfigStore::flushSave() {
    m_saveTimer.stop();
    if (m_dirty) {
        if (save()) {
            m_dirty = false;
        }
    }
}

void AppConfigStore::load() {
    QFile f(configPath());
    if (!f.open(QIODevice::ReadOnly)) {
        return;
    }
    const QJsonDocument doc = QJsonDocument::fromJson(f.readAll());
    if (!doc.isObject()) {
        return;
    }
    const QJsonObject obj = doc.object();
    m_serverUrl = fixedServerUrl();
    m_authToken = obj.value(QStringLiteral("auth_token")).toString();
    m_username = obj.value(QStringLiteral("username")).toString();
    m_displayName = obj.value(QStringLiteral("display_name")).toString();
    if (const QString b = obj.value(QStringLiteral("brand_name")).toString().trimmed(); !b.isEmpty()) {
        m_brandName = b;
    }
    m_activeProfileId = obj.value(QStringLiteral("active_profile_id")).toInt(0);
    if (const QString tm = obj.value(QStringLiteral("theme_mode")).toString(); tm == QStringLiteral("dark") || tm == QStringLiteral("light")) {
        m_themeMode = tm;
    }
    if (const QString dd = obj.value(QStringLiteral("download_dir")).toString().trimmed(); !dd.isEmpty()) {
        m_downloadDir = QDir::cleanPath(dd);
    }
    if (const QString pe = obj.value(QStringLiteral("player_engine")).toString(); pe == QStringLiteral("vlc") || pe == QStringLiteral("mpv")) {
        m_playerEngine = pe;
    }
    if (const QString mm = obj.value(QStringLiteral("multi_server_mode")).toString().trimmed().toLower();
        mm == QStringLiteral("balanced") || mm == QStringLiteral("turbo") || mm == QStringLiteral("single")) {
        m_multiServerMode = mm;
    }
    m_volume = qBound(0.0, obj.value(QStringLiteral("volume")).toDouble(100.0), 150.0);
    m_prefAudioLang = obj.value(QStringLiteral("pref_audio_lang")).toString().trimmed().toLower();
    m_prefSubtitleLang = obj.value(QStringLiteral("pref_subtitle_lang")).toString().trimmed().toLower();

    if (const QString mp3d = obj.value(QStringLiteral("mp3_export_dir")).toString().trimmed(); !mp3d.isEmpty()) {
        m_mp3ExportDir = QDir::cleanPath(mp3d);
    }
    QStringList saved;
    const QJsonArray savedArr = obj.value(QStringLiteral("mp3_saved_folders")).toArray();
    for (const QJsonValue& v : savedArr) {
        const QString clean = QDir::cleanPath(v.toString().trimmed());
        if (!clean.isEmpty() && !saved.contains(clean, Qt::CaseInsensitive)) {
            saved.append(clean);
            if (saved.size() >= 6) break;
        }
    }
    m_mp3SavedFolders = saved;
    const int br = obj.value(QStringLiteral("mp3_bitrate")).toInt(320);
    m_mp3Bitrate = (br == 128 || br == 192 || br == 320) ? br : 320;
    m_mp3EmbedArt = obj.value(QStringLiteral("mp3_embed_art")).toBool(true);
    m_mp3CarStereoMode = obj.value(QStringLiteral("mp3_car_stereo_mode")).toBool(false);
    const QString fl = obj.value(QStringLiteral("mp3_folder_layout")).toString().trimmed().toLower();
    m_mp3FolderLayout = (fl == QStringLiteral("flat")) ? QStringLiteral("flat") : QStringLiteral("collection");
    m_mp3PrefixTrackNumber = obj.value(QStringLiteral("mp3_prefix_track_number")).toBool(false);
    m_mp3WriteM3u = obj.value(QStringLiteral("mp3_write_m3u")).toBool(false);
    m_mp3SkipExisting = obj.value(QStringLiteral("mp3_skip_existing")).toBool(true);
    m_mp3SkipDuplicates = obj.value(QStringLiteral("mp3_skip_duplicates")).toBool(true);
    m_mp3ContinueNumbering = obj.value(QStringLiteral("mp3_continue_numbering")).toBool(true);
    m_mp3StudioAutoDl = obj.value(QStringLiteral("mp3_studio_auto_dl")).toBool(false);
    const QString prm = obj.value(QStringLiteral("personal_routing_mode")).toString().trimmed().toLower();
    m_personalRoutingMode = (prm == QStringLiteral("strict") || prm == QStringLiteral("server")) ? prm : QStringLiteral("auto");
    m_personalChannelId = obj.value(QStringLiteral("personal_channel_id")).toInteger(0);
    m_personalChannelTitle = obj.value(QStringLiteral("personal_channel_title")).toString().trimmed();
    m_personalApiIdOverride = obj.value(QStringLiteral("personal_api_id_override")).toInt(0);
    m_personalPinnedMsgId = obj.value(QStringLiteral("personal_pinned_msg_id")).toInt(0);
    m_personalPendingBotsRemaining = qMax(0, obj.value(QStringLiteral("personal_pending_bots_remaining")).toInt(0));
    m_personalPendingBotsTarget = qMax(0, obj.value(QStringLiteral("personal_pending_bots_target")).toInt(0));
    m_personalPendingBotsNextAt = qMax<qint64>(0, obj.value(QStringLiteral("personal_pending_bots_next_at")).toInteger(0));
    m_personalPendingBotsReason = obj.value(QStringLiteral("personal_pending_bots_reason")).toString().trimmed();
    m_driveEnabled = obj.value(QStringLiteral("drive_enabled")).toBool(false);
    m_driveChannelId = obj.value(QStringLiteral("drive_channel_id")).toInteger(0);
    m_driveChannelTitle = obj.value(QStringLiteral("drive_channel_title")).toString().trimmed();
    if (const QString dl = obj.value(QStringLiteral("drive_letter")).toString().trimmed().toUpper();
        dl.size() == 1 && dl[0] >= QLatin1Char('G') && dl[0] <= QLatin1Char('Z')) {
        m_driveLetter = dl;
    }
    m_driveCacheCapGb = qBound(2, obj.value(QStringLiteral("drive_cache_cap_gb")).toInt(5), 20);
    m_driveExposeBranchesRo = obj.value(QStringLiteral("drive_expose_branches_ro")).toBool(false);
    m_driveSplitForSpeed = obj.value(QStringLiteral("drive_split_for_speed")).toBool(false);
    m_driveDebounceSec = qBound(5, obj.value(QStringLiteral("drive_debounce_sec")).toInt(7), 10);
    m_driveAutoMount = obj.value(QStringLiteral("drive_auto_mount")).toBool(false);
    m_spotifyClientId = obj.value(QStringLiteral("spotify_client_id")).toString().trimmed();
    m_spotifyClientSecret = obj.value(QStringLiteral("spotify_client_secret")).toString().trimmed();
    m_spotifyAccessToken = obj.value(QStringLiteral("spotify_access_token")).toString();
    m_spotifyRefreshToken = obj.value(QStringLiteral("spotify_refresh_token")).toString();
    m_spotifyExpiresAtMs = obj.value(QStringLiteral("spotify_expires_at_ms")).toInteger(0);
}

bool AppConfigStore::save() const {
    QDir().mkpath(m_dir);
    QJsonObject obj;
    obj.insert(QStringLiteral("server_url"), m_serverUrl);
    obj.insert(QStringLiteral("auth_token"), m_authToken);
    obj.insert(QStringLiteral("username"), m_username);
    obj.insert(QStringLiteral("display_name"), m_displayName);
    obj.insert(QStringLiteral("brand_name"), m_brandName);
    obj.insert(QStringLiteral("active_profile_id"), m_activeProfileId);
    obj.insert(QStringLiteral("theme_mode"), m_themeMode);
    obj.insert(QStringLiteral("download_dir"), m_downloadDir);
    obj.insert(QStringLiteral("player_engine"), m_playerEngine);
    obj.insert(QStringLiteral("multi_server_mode"), m_multiServerMode);
    obj.insert(QStringLiteral("volume"), m_volume);
    obj.insert(QStringLiteral("pref_audio_lang"), m_prefAudioLang);
    obj.insert(QStringLiteral("pref_subtitle_lang"), m_prefSubtitleLang);
    obj.insert(QStringLiteral("mp3_export_dir"), m_mp3ExportDir);
    obj.insert(QStringLiteral("mp3_saved_folders"), QJsonArray::fromStringList(m_mp3SavedFolders));
    obj.insert(QStringLiteral("mp3_bitrate"), m_mp3Bitrate);
    obj.insert(QStringLiteral("mp3_embed_art"), m_mp3EmbedArt);
    obj.insert(QStringLiteral("mp3_car_stereo_mode"), m_mp3CarStereoMode);
    obj.insert(QStringLiteral("mp3_folder_layout"), m_mp3FolderLayout);
    obj.insert(QStringLiteral("mp3_prefix_track_number"), m_mp3PrefixTrackNumber);
    obj.insert(QStringLiteral("mp3_write_m3u"), m_mp3WriteM3u);
    obj.insert(QStringLiteral("mp3_skip_existing"), m_mp3SkipExisting);
    obj.insert(QStringLiteral("mp3_skip_duplicates"), m_mp3SkipDuplicates);
    obj.insert(QStringLiteral("mp3_continue_numbering"), m_mp3ContinueNumbering);
    obj.insert(QStringLiteral("mp3_studio_auto_dl"), m_mp3StudioAutoDl);
    obj.insert(QStringLiteral("personal_routing_mode"), m_personalRoutingMode);
    obj.insert(QStringLiteral("personal_channel_id"), m_personalChannelId);
    obj.insert(QStringLiteral("personal_channel_title"), m_personalChannelTitle);
    obj.insert(QStringLiteral("personal_api_id_override"), m_personalApiIdOverride);
    obj.insert(QStringLiteral("personal_pinned_msg_id"), m_personalPinnedMsgId);
    obj.insert(QStringLiteral("personal_pending_bots_remaining"), m_personalPendingBotsRemaining);
    obj.insert(QStringLiteral("personal_pending_bots_target"), m_personalPendingBotsTarget);
    obj.insert(QStringLiteral("personal_pending_bots_next_at"), m_personalPendingBotsNextAt);
    obj.insert(QStringLiteral("personal_pending_bots_reason"), m_personalPendingBotsReason);
    obj.insert(QStringLiteral("drive_enabled"), m_driveEnabled);
    obj.insert(QStringLiteral("drive_channel_id"), m_driveChannelId);
    obj.insert(QStringLiteral("drive_channel_title"), m_driveChannelTitle);
    obj.insert(QStringLiteral("drive_letter"), m_driveLetter);
    obj.insert(QStringLiteral("drive_cache_cap_gb"), m_driveCacheCapGb);
    obj.insert(QStringLiteral("drive_expose_branches_ro"), m_driveExposeBranchesRo);
    obj.insert(QStringLiteral("drive_split_for_speed"), m_driveSplitForSpeed);
    obj.insert(QStringLiteral("drive_debounce_sec"), m_driveDebounceSec);
    obj.insert(QStringLiteral("drive_auto_mount"), m_driveAutoMount);
    obj.insert(QStringLiteral("spotify_client_id"), m_spotifyClientId);
    obj.insert(QStringLiteral("spotify_client_secret"), m_spotifyClientSecret);
    obj.insert(QStringLiteral("spotify_access_token"), m_spotifyAccessToken);
    obj.insert(QStringLiteral("spotify_refresh_token"), m_spotifyRefreshToken);
    obj.insert(QStringLiteral("spotify_expires_at_ms"), m_spotifyExpiresAtMs);

    QSaveFile f(configPath());
    if (!f.open(QIODevice::WriteOnly | QIODevice::Truncate)) {
        return false;
    }
    f.write(QJsonDocument(obj).toJson(QJsonDocument::Indented));
    return f.commit();
}
