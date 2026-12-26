#pragma once

#include <QObject>
#include <QString>
#include <QStringList>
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

    QString multiServerMode() const { return m_multiServerMode; } // "balanced" (default) | "turbo" | "single"
    void setMultiServerMode(const QString& mode);

    double volume() const { return m_volume; }
    void setVolume(double v);

    QString prefAudioLang() const { return m_prefAudioLang; }
    void setPrefAudioLang(const QString& lang);

    QString prefSubtitleLang() const { return m_prefSubtitleLang; }
    void setPrefSubtitleLang(const QString& lang);

    QString mp3ExportDir() const { return m_mp3ExportDir; }
    QString defaultMp3ExportDir() const { return m_defaultMp3ExportDir; }
    void setMp3ExportDir(const QString& dir);

    QStringList mp3SavedFolders() const { return m_mp3SavedFolders; }
    void setMp3SavedFolders(const QStringList& folders);

    int mp3Bitrate() const { return m_mp3Bitrate; }
    void setMp3Bitrate(int kbps);

    bool mp3EmbedArt() const { return m_mp3EmbedArt; }
    void setMp3EmbedArt(bool enabled);

    bool mp3CarStereoMode() const { return m_mp3CarStereoMode; }
    void setMp3CarStereoMode(bool enabled);

    QString mp3FolderLayout() const { return m_mp3FolderLayout; } // "collection" | "flat"
    void setMp3FolderLayout(const QString& layout);

    bool mp3PrefixTrackNumber() const { return m_mp3PrefixTrackNumber; }
    void setMp3PrefixTrackNumber(bool enabled);

    bool mp3WriteM3u() const { return m_mp3WriteM3u; }
    void setMp3WriteM3u(bool enabled);

    bool mp3SkipExisting() const { return m_mp3SkipExisting; }
    void setMp3SkipExisting(bool enabled);

    bool mp3SkipDuplicates() const { return m_mp3SkipDuplicates; }
    void setMp3SkipDuplicates(bool enabled);

    bool mp3ContinueNumbering() const { return m_mp3ContinueNumbering; }
    void setMp3ContinueNumbering(bool enabled);

    bool mp3StudioAutoDl() const { return m_mp3StudioAutoDl; }
    void setMp3StudioAutoDl(bool enabled);

    // Personal Channel Bridge non-secret preferences (bot tokens live strictly in DpapiVault!)
    QString personalRoutingMode() const { return m_personalRoutingMode; } // "auto" | "strict" | "server"
    void setPersonalRoutingMode(const QString& mode);
    qint64 personalChannelId() const { return m_personalChannelId; }
    void setPersonalChannelId(qint64 id);
    QString personalChannelTitle() const { return m_personalChannelTitle; }
    void setPersonalChannelTitle(const QString& title);
    int personalApiIdOverride() const { return m_personalApiIdOverride; }
    void setPersonalApiIdOverride(int apiId);
    int personalPinnedMsgId() const { return m_personalPinnedMsgId; }
    void setPersonalPinnedMsgId(int msgId);
    // Persisted deferred @BotFather bot-creation queue (non-secret metadata only)
    int personalPendingBotsRemaining() const { return m_personalPendingBotsRemaining; }
    int personalPendingBotsTarget() const { return m_personalPendingBotsTarget; }
    qint64 personalPendingBotsNextAt() const { return m_personalPendingBotsNextAt; }
    QString personalPendingBotsReason() const { return m_personalPendingBotsReason; }
    void setPersonalPendingBots(int remaining, int target, qint64 nextAtUnix, const QString& reason);
    void clearPersonalPendingBots();

    // AuroraDrive non-secret preferences (bot tokens & E2E keys live strictly in DPAPI drive_vault.bin!)
    bool driveEnabled() const { return m_driveEnabled; }
    void setDriveEnabled(bool enabled);
    qint64 driveChannelId() const { return m_driveChannelId; }
    void setDriveChannelId(qint64 id);
    QString driveChannelTitle() const { return m_driveChannelTitle; }
    void setDriveChannelTitle(const QString& title);
    QString driveLetter() const { return m_driveLetter; }
    void setDriveLetter(const QString& letter);
    int driveCacheCapGb() const { return m_driveCacheCapGb; }
    void setDriveCacheCapGb(int gb);
    bool driveExposeBranchesRo() const { return m_driveExposeBranchesRo; }
    void setDriveExposeBranchesRo(bool on);
    bool driveSplitForSpeed() const { return m_driveSplitForSpeed; }
    void setDriveSplitForSpeed(bool on);
    int driveDebounceSec() const { return m_driveDebounceSec; }
    void setDriveDebounceSec(int sec);
    bool driveAutoMount() const { return m_driveAutoMount; }
    void setDriveAutoMount(bool on);

    QString spotifyClientId() const { return m_spotifyClientId; }
    void setSpotifyClientId(const QString& id);

    QString spotifyClientSecret() const { return m_spotifyClientSecret; }
    void setSpotifyClientSecret(const QString& secret);

    QString spotifyAccessToken() const { return m_spotifyAccessToken; }
    QString spotifyRefreshToken() const { return m_spotifyRefreshToken; }
    qint64 spotifyExpiresAtMs() const { return m_spotifyExpiresAtMs; }
    void setSpotifyTokens(const QString& accessToken, const QString& refreshToken, qint64 expiresAtMs);
    void clearSpotifyCredentials(bool keepClientId = false);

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
    QString m_multiServerMode = QStringLiteral("balanced");
    double m_volume = 100.0;
    QString m_prefAudioLang;
    QString m_prefSubtitleLang;
    QString m_defaultMp3ExportDir;
    QString m_mp3ExportDir;
    QStringList m_mp3SavedFolders;
    int m_mp3Bitrate = 320;
    bool m_mp3EmbedArt = true;
    bool m_mp3CarStereoMode = false;
    QString m_mp3FolderLayout = QStringLiteral("collection");
    bool m_mp3PrefixTrackNumber = false;
    bool m_mp3WriteM3u = false;
    bool m_mp3SkipExisting = true;
    bool m_mp3SkipDuplicates = true;
    bool m_mp3ContinueNumbering = true;
    bool m_mp3StudioAutoDl = false;
    QString m_personalRoutingMode = QStringLiteral("auto");
    qint64 m_personalChannelId = 0;
    QString m_personalChannelTitle;
    int m_personalApiIdOverride = 0;
    int m_personalPinnedMsgId = 0;
    int m_personalPendingBotsRemaining = 0;
    int m_personalPendingBotsTarget = 0;
    qint64 m_personalPendingBotsNextAt = 0;
    QString m_personalPendingBotsReason;
    bool m_driveEnabled = false;
    qint64 m_driveChannelId = 0;
    QString m_driveChannelTitle;
    QString m_driveLetter = QStringLiteral("Z");
    int m_driveCacheCapGb = 5;
    bool m_driveExposeBranchesRo = false;
    bool m_driveSplitForSpeed = false;
    int m_driveDebounceSec = 7;
    bool m_driveAutoMount = false;
    QString m_spotifyClientId;
    QString m_spotifyClientSecret;
    QString m_spotifyAccessToken;
    QString m_spotifyRefreshToken;
    qint64 m_spotifyExpiresAtMs = 0;
};
