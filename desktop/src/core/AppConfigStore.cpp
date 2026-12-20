#include "core/AppConfigStore.hpp"

#include <QDir>
#include <QFile>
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
        m_dirty = false;
        save();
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
    m_volume = qBound(0.0, obj.value(QStringLiteral("volume")).toDouble(100.0), 150.0);
    m_prefAudioLang = obj.value(QStringLiteral("pref_audio_lang")).toString().trimmed().toLower();
    m_prefSubtitleLang = obj.value(QStringLiteral("pref_subtitle_lang")).toString().trimmed().toLower();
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
    obj.insert(QStringLiteral("volume"), m_volume);
    obj.insert(QStringLiteral("pref_audio_lang"), m_prefAudioLang);
    obj.insert(QStringLiteral("pref_subtitle_lang"), m_prefSubtitleLang);

    QSaveFile f(configPath());
    if (!f.open(QIODevice::WriteOnly | QIODevice::Truncate)) {
        return false;
    }
    f.write(QJsonDocument(obj).toJson(QJsonDocument::Indented));
    return f.commit();
}
