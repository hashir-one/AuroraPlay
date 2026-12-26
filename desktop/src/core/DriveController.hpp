#pragma once

#include <QJsonObject>
#include <QNetworkAccessManager>
#include <QObject>
#include <QStringList>
#include <QTimer>
#include <QVariantList>
#include <QVariantMap>
#include <functional>

class AppConfigStore;

// Manages AuroraDrive by attaching to the standalone `personal-proxy.exe --daemon` process
// via its ACL-protected daemon.json lockfile. Closing AuroraPlay.exe never stops the daemon
// or unmounts Z:\. Bot tokens and optional E2E keys remain strictly inside Windows DPAPI.
class DriveController : public QObject {
    Q_OBJECT
    Q_PROPERTY(bool daemonConnected READ daemonConnected NOTIFY stateChanged)
    Q_PROPERTY(bool configured READ configured NOTIFY stateChanged)
    Q_PROPERTY(bool ready READ ready NOTIFY stateChanged)
    Q_PROPERTY(qint64 channelId READ channelId NOTIFY stateChanged)
    Q_PROPERTY(QString channelTitle READ channelTitle NOTIFY stateChanged)
    Q_PROPERTY(bool e2eEnabled READ e2eEnabled NOTIFY stateChanged)
    Q_PROPERTY(bool unlocked READ unlocked NOTIFY stateChanged)
    Q_PROPERTY(bool mounted READ mounted NOTIFY stateChanged)
    Q_PROPERTY(QString mountPath READ mountPath NOTIFY stateChanged)
    Q_PROPERTY(QString driveLetter READ driveLetter WRITE setDriveLetter NOTIFY settingsChanged)
    Q_PROPERTY(int cacheCapGb READ cacheCapGb WRITE setCacheCapGb NOTIFY settingsChanged)
    Q_PROPERTY(bool exposeBranchesRo READ exposeBranchesRo WRITE setExposeBranchesRo NOTIFY settingsChanged)
    Q_PROPERTY(bool splitForSpeed READ splitForSpeed WRITE setSplitForSpeed NOTIFY settingsChanged)
    Q_PROPERTY(int debounceSec READ debounceSec WRITE setDebounceSec NOTIFY settingsChanged)
    Q_PROPERTY(bool autoMount READ autoMount WRITE setAutoMount NOTIFY settingsChanged)
    Q_PROPERTY(bool autostart READ autostart NOTIFY stateChanged)
    Q_PROPERTY(bool syncPaused READ syncPaused NOTIFY stateChanged)
    Q_PROPERTY(int pendingDrafts READ pendingDrafts NOTIFY stateChanged)
    Q_PROPERTY(int pendingUploads READ pendingUploads NOTIFY stateChanged)
    Q_PROPERTY(int uploadingCount READ uploadingCount NOTIFY stateChanged)
    Q_PROPERTY(int fileCount READ fileCount NOTIFY stateChanged)
    Q_PROPERTY(int folderCount READ folderCount NOTIFY stateChanged)
    Q_PROPERTY(qint64 totalStoredBytes READ totalStoredBytes NOTIFY stateChanged)
    Q_PROPERTY(qint64 cacheUsedBytes READ cacheUsedBytes NOTIFY stateChanged)
    Q_PROPERTY(qint64 cacheCapBytes READ cacheCapBytes NOTIFY stateChanged)
    Q_PROPERTY(int botCount READ botCount NOTIFY stateChanged)
    Q_PROPERTY(QVariantList botStatuses READ botStatuses NOTIFY stateChanged)
    Q_PROPERTY(QString currentPath READ currentPath NOTIFY treeChanged)
    Q_PROPERTY(bool showingTrash READ showingTrash NOTIFY treeChanged)
    Q_PROPERTY(QVariantList folders READ folders NOTIFY treeChanged)
    Q_PROPERTY(QVariantList files READ files NOTIFY treeChanged)
    Q_PROPERTY(QVariantList drafts READ drafts NOTIFY draftsChanged)
    Q_PROPERTY(QVariantList transfers READ transfers NOTIFY transfersChanged)
    Q_PROPERTY(bool hasActiveTransfers READ hasActiveTransfers NOTIFY transfersChanged)
    Q_PROPERTY(int activeTransferCount READ activeTransferCount NOTIFY transfersChanged)
    Q_PROPERTY(double overallUploadProgress READ overallUploadProgress NOTIFY transfersChanged)
    Q_PROPERTY(qint64 totalTransferSpeedBps READ totalTransferSpeedBps NOTIFY transfersChanged)
    Q_PROPERTY(bool webClientRunning READ webClientRunning NOTIFY stateChanged)
    Q_PROPERTY(quint64 webClientLimitBytes READ webClientLimitBytes NOTIFY stateChanged)
    Q_PROPERTY(bool webClientNeedsRaise READ webClientNeedsRaise NOTIFY stateChanged)
    Q_PROPERTY(QString lastError READ lastError NOTIFY stateChanged)
    Q_PROPERTY(bool busy READ busy NOTIFY stateChanged)
    Q_PROPERTY(bool hasPersonalBotsToReuse READ hasPersonalBotsToReuse NOTIFY stateChanged)
    Q_PROPERTY(int personalBotCountToReuse READ personalBotCountToReuse NOTIFY stateChanged)
    Q_PROPERTY(bool hasSavedPersonalSession READ hasSavedPersonalSession NOTIFY stateChanged)
    // Drive setup wizard state (strictly action="drive_setup", NO bridge bot!)
    Q_PROPERTY(bool setupActive READ setupActive NOTIFY setupChanged)
    Q_PROPERTY(QString setupStage READ setupStage NOTIFY setupChanged)
    Q_PROPERTY(QString setupMessage READ setupMessage NOTIFY setupChanged)
    Q_PROPERTY(QString setupError READ setupError NOTIFY setupChanged)
    Q_PROPERTY(QStringList setupQrRows READ setupQrRows NOTIFY setupChanged)
    Q_PROPERTY(QVariantList setupChannels READ setupChannels NOTIFY setupChanged)
    Q_PROPERTY(QVariantList setupBots READ setupBots NOTIFY setupChanged)
    Q_PROPERTY(QStringList setupWarnings READ setupWarnings NOTIFY setupChanged)

public:
    explicit DriveController(AppConfigStore* config, QObject* parent = nullptr);
    ~DriveController() override = default;

    bool daemonConnected() const { return m_daemonConnected; }
    bool configured() const { return m_configured; }
    bool ready() const { return m_ready; }
    qint64 channelId() const { return m_channelId; }
    QString channelTitle() const { return m_channelTitle; }
    bool e2eEnabled() const { return m_e2eEnabled; }
    bool unlocked() const { return m_unlocked; }
    bool mounted() const { return m_mounted; }
    QString mountPath() const { return m_mountPath; }
    QString driveLetter() const;
    Q_INVOKABLE void setDriveLetter(const QString& letter);
    int cacheCapGb() const;
    Q_INVOKABLE void setCacheCapGb(int gb);
    bool exposeBranchesRo() const;
    Q_INVOKABLE void setExposeBranchesRo(bool on);
    bool splitForSpeed() const;
    Q_INVOKABLE void setSplitForSpeed(bool on);
    int debounceSec() const;
    Q_INVOKABLE void setDebounceSec(int sec);
    bool autoMount() const;
    Q_INVOKABLE void setAutoMount(bool on);
    bool autostart() const { return m_autostart; }
    bool syncPaused() const { return m_syncPaused; }
    int pendingDrafts() const { return m_pendingDrafts; }
    int pendingUploads() const { return m_pendingUploads; }
    int uploadingCount() const { return m_uploadingCount; }
    int fileCount() const { return m_fileCount; }
    int folderCount() const { return m_folderCount; }
    qint64 totalStoredBytes() const { return m_totalStoredBytes; }
    qint64 cacheUsedBytes() const { return m_cacheUsedBytes; }
    qint64 cacheCapBytes() const { return m_cacheCapBytes; }
    int botCount() const { return m_botCount; }
    QVariantList botStatuses() const { return m_botStatuses; }
    QString currentPath() const { return m_currentPath; }
    bool showingTrash() const { return m_showingTrash; }
    QVariantList folders() const { return m_folders; }
    QVariantList files() const { return m_files; }
    QVariantList drafts() const { return m_drafts; }
    QVariantList transfers() const { return m_transfers; }
    bool hasActiveTransfers() const { return m_hasActiveTransfers; }
    int activeTransferCount() const { return m_activeTransferCount; }
    double overallUploadProgress() const { return m_overallUploadProgress; }
    qint64 totalTransferSpeedBps() const { return m_totalTransferSpeedBps; }
    bool webClientRunning() const { return m_webClientRunning; }
    quint64 webClientLimitBytes() const { return m_webClientLimitBytes; }
    bool webClientNeedsRaise() const { return m_webClientNeedsRaise; }
    QString lastError() const { return m_lastError; }
    bool busy() const { return m_busy; }
    bool hasPersonalBotsToReuse() const { return m_personalBotCount > 0; }
    int personalBotCountToReuse() const { return m_personalBotCount; }
    bool hasSavedPersonalSession() const { return m_hasSavedPersonalSession; }

    bool setupActive() const;
    QString setupStage() const { return m_setupStage; }
    QString setupMessage() const { return m_setupMessage; }
    QString setupError() const { return m_setupError; }
    QStringList setupQrRows() const { return m_setupQrRows; }
    QVariantList setupChannels() const { return m_setupChannels; }
    QVariantList setupBots() const { return m_setupBots; }
    QStringList setupWarnings() const { return m_setupWarnings; }

    Q_INVOKABLE void ensureDaemonAttached();
    Q_INVOKABLE void quitDaemon();
    Q_INVOKABLE void refreshAll();
    Q_INVOKABLE void refreshStatus();
    Q_INVOKABLE void refreshTree(const QString& path = QString(), bool includeTrashed = false);
    Q_INVOKABLE void refreshDrafts();
    Q_INVOKABLE void mergeAllDrafts();
    Q_INVOKABLE void refreshTransfers();
    Q_INVOKABLE void clearFinishedTransfers();
    Q_INVOKABLE void refreshWebClientStatus();
    Q_INVOKABLE void refreshDaemonStatus();
    Q_INVOKABLE void mountDrive();
    Q_INVOKABLE void unmountDrive();
    Q_INVOKABLE void openMountInExplorer();
    Q_INVOKABLE void setAutostart(bool enable);
    Q_INVOKABLE void setSyncPaused(bool paused);
    Q_INVOKABLE void raiseWebClientLimit();
    Q_INVOKABLE void unlockVault(const QString& passphrase);
    Q_INVOKABLE void lockVault();
    Q_INVOKABLE void mkdir(const QString& path);
    Q_INVOKABLE void uploadLocalPaths(const QStringList& localPaths, const QString& branch = QString(),
                                      const QString& note = QString(), bool encrypt = false);
    Q_INVOKABLE void downloadCommitToFolder(const QString& commitId, const QString& fileName, const QString& dstDir);
    Q_INVOKABLE void checkoutBranch(const QString& commitId, const QString& branch);
    Q_INVOKABLE void mergeBranch(const QString& path, const QString& branch);
    Q_INVOKABLE void dropBranch(const QString& path, const QString& branch);
    Q_INVOKABLE void trashFile(const QString& path);
    Q_INVOKABLE void restoreFile(const QString& path);
    Q_INVOKABLE void runGarbageCollect(bool emptyTrash, bool keepHistory = false);
    Q_INVOKABLE void syncIndex();
    Q_INVOKABLE void clearCache();
    Q_INVOKABLE void configureManual(int apiId, const QString& apiHash, qint64 driveChannelId,
                                       const QString& driveTitle, const QStringList& botTokens,
                                       bool reusePersonalBots, bool e2eEnabled,
                                       const QString& passphrase, bool rememberPassphrase);
    Q_INVOKABLE void startDriveAutoSetup(const QString& mode, int apiId, const QString& apiHash,
                                         const QString& phone, const QString& channelTitle,
                                         int botCount, bool reusePersonalBots,
                                         const QString& bridgeBotUsername,
                                         bool e2eEnabled, const QString& passphrase,
                                         bool rememberPassphrase,
                                         bool useSavedSession = false);
    Q_INVOKABLE void confirmDriveAutoSelection(qint64 channelId, bool createNewChannel,
                                               const QString& channelTitle,
                                               const QStringList& reuseBotUsernames,
                                               int targetBotCount);
    Q_INVOKABLE void submitDriveAutoCode(const QString& code);
    Q_INVOKABLE void submitDriveAutoPassword(const QString& password);
    Q_INVOKABLE void cancelDriveAutoSetup();
    Q_INVOKABLE void resetSetupFeedback();
    Q_INVOKABLE void clearDriveConfig();

    static QString driveDataDirForConfig(const QString& configDir);
    static bool parseDaemonLockJson(const QByteArray& raw, int* portOut, QString* tokenOut);
    static bool isIsolatedDriveChannel(qint64 driveChannelId, qint64 personalChannelId);

signals:
    void stateChanged();
    void settingsChanged();
    void treeChanged();
    void draftsChanged();
    void transfersChanged();
    void setupChanged();
    void setupCompleted(qint64 channelId, const QString& title);
    void toastRequested(const QString& message);

private:
    bool readLockfile();
    void spawnDaemonDetached();
    void requestJson(const QByteArray& method, const QString& path, const QJsonObject& body,
                     std::function<void(const QJsonObject&, const QString&)> cb);
    void dispatchPendingSetup();
    void pollSetupStatus();
    void claimSetupResult();
    void applyConfigureAndPersist(int apiId, const QString& apiHash, qint64 driveChannelId,
                                  const QString& driveTitle, const QStringList& tokens,
                                  bool e2eEnabled, const QString& passphrase, bool rememberPassphrase);
    void refreshPersonalReuseHint();
    void adjustPollCadence();

    AppConfigStore* m_config = nullptr;
    QNetworkAccessManager m_nam;
    QTimer m_pollTimer;
    QTimer m_setupPollTimer;
    QTimer m_attachRetryTimer;

    int m_daemonPort = 0;
    QString m_daemonToken;
    bool m_daemonConnected = false;
    bool m_spawnedRecently = false;
    bool m_configured = false;
    bool m_ready = false;
    qint64 m_channelId = 0;
    QString m_channelTitle;
    bool m_e2eEnabled = false;
    bool m_unlocked = true;
    bool m_mounted = false;
    QString m_mountPath;
    bool m_autostart = false;
    bool m_syncPaused = false;
    int m_pendingDrafts = 0;
    int m_pendingUploads = 0;
    int m_uploadingCount = 0;
    int m_fileCount = 0;
    int m_folderCount = 0;
    qint64 m_totalStoredBytes = 0;
    quint64 m_lastIndexRev = 0;
    int m_lastPendingUploads = -1;
    int m_lastUploadingCount = -1;
    bool m_hasActiveTransfers = false;
    int m_activeTransferCount = 0;
    double m_overallUploadProgress = 0.0;
    qint64 m_totalTransferSpeedBps = 0;
    qint64 m_cacheUsedBytes = 0;
    qint64 m_cacheCapBytes = 5LL * 1024 * 1024 * 1024;
    int m_botCount = 0;
    QVariantList m_botStatuses;
    int m_personalBotCount = 0;
    bool m_hasSavedPersonalSession = false;

    QString m_currentPath = QStringLiteral("/");
    bool m_showingTrash = false;
    QVariantList m_folders;
    QVariantList m_files;
    QVariantList m_drafts;
    QVariantList m_transfers;
    int m_lastPendingDrafts = -1;

    bool m_webClientRunning = false;
    quint64 m_webClientLimitBytes = 50000000;
    bool m_webClientNeedsRaise = true;
    QString m_lastError;
    bool m_busy = false;

    // Drive setup wizard state
    QString m_setupStage = QStringLiteral("idle");
    QString m_setupMessage;
    QString m_setupError;
    QStringList m_setupQrRows;
    QVariantList m_setupChannels;
    QVariantList m_setupBots;
    QStringList m_setupWarnings;
    bool m_setupPollBusy = false;
    bool m_setupClaimBusy = false;
    bool m_hasPendingSetup = false;
    QJsonObject m_pendingSetupBody;
    int m_pendingApiId = 0;
    QString m_pendingApiHash;
    bool m_pendingReusePersonal = true;
    bool m_pendingE2E = false;
    QString m_pendingPassphrase;
    bool m_pendingRememberPass = false;
};
