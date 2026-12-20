#pragma once

#include <QObject>
#include <QString>
#include <QTimer>

class AppConfigStore : public QObject {
    Q_OBJECT
public:
    explicit AppConfigStore(const QString& customDir = QString(), QObject* parent = nullptr);
    ~AppConfigStore() override;

    QString configDir() const { return m_dir; }
    QString configPath() const;
    QString downloadsStatePath() const;
    QString thumbCacheDir() const;

    static QString fixedServerUrl() { return QStringLiteral("https://oracle.hxdev.in"); }
    QString serverUrl() const { return fixedServerUrl(); }
    void setServerUrl(const QString& url);

    QString authToken() const { return m_authToken; }
    void setAuthToken(const QString& token);

    QString username() const { return m_username; }
    void setUsername(const QString& username);

    QString displayName() const { return m_displayName; }
    void setDisplayName(const QString& displayName);

    QString brandName() const { return m_brandName; }
    void setBrandName(const QString& brandName);

    int activeProfileId() const { return m_activeProfileId; }
    void setActiveProfileId(int profileId);

    QString themeMode() const { return m_themeMode; } // "light" (Frosted Pearl) or "dark" (Smoked Obsidian)
    void setThemeMode(const QString& mode);

    QString downloadDir() const { return m_downloadDir; }
    void setDownloadDir(const QString& dir);

    QString playerEngine() const { return m_playerEngine; } // "mpv" (Option A embedded) or "vlc"
    void setPlayerEngine(const QString& engine);

    double volume() const { return m_volume; }
    void setVolume(double v);

    QString prefAudioLang() const { return m_prefAudioLang; }
    void setPrefAudioLang(const QString& lang);

    QString prefSubtitleLang() const { return m_prefSubtitleLang; }
    void setPrefSubtitleLang(const QString& lang);

    void clearSession();
    void load();
    void scheduleSave();
    void flushSave();
    bool save() const;

private:
    static QString normalizeBaseUrl(const QString& raw);

    QTimer m_saveTimer;
    bool m_dirty = false;

    QString m_dir;
    QString m_serverUrl = QStringLiteral("https://oracle.hxdev.in");
    QString m_authToken;
    QString m_username;
    QString m_displayName;
    QString m_brandName = QStringLiteral("AuroraPlay");
    int m_activeProfileId = 0;
    QString m_themeMode = QStringLiteral("light");
    QString m_downloadDir;
    QString m_playerEngine = QStringLiteral("mpv");
    double m_volume = 100.0;
    QString m_prefAudioLang;
    QString m_prefSubtitleLang;
};
