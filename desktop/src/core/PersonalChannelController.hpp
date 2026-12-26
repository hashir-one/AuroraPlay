#pragma once

#include <QNetworkAccessManager>
#include <QObject>
#include <QPointer>
#include <QProcess>
#include <QStringList>
#include <QTimer>
#include <QVariantList>
#include <QVariantMap>
#include <functional>

class AppConfigStore;
class AuroraApiClient;

// Manages the local Windows Go gotd/td sidecar (personal-proxy.exe), DPAPI-encrypted
// bot tokens, server link/ensure-media calls, pinned index recovery, and AP1: pairing.
// Bot tokens NEVER leave this device.
class PersonalChannelController : public QObject {
    Q_OBJECT
    Q_PROPERTY(bool sidecarRunning READ sidecarRunning NOTIFY stateChanged)
    Q_PROPERTY(bool sidecarReady READ sidecarReady NOTIFY stateChanged)
    Q_PROPERTY(int sidecarPort READ sidecarPort NOTIFY stateChanged)
    Q_PROPERTY(bool linked READ linked NOTIFY stateChanged)
    Q_PROPERTY(QString routingMode READ routingMode WRITE setRoutingMode NOTIFY stateChanged)
    Q_PROPERTY(qint64 channelId READ channelId NOTIFY stateChanged)
    Q_PROPERTY(QString channelTitle READ channelTitle NOTIFY stateChanged)
    Q_PROPERTY(QString bridgeBotUsername READ bridgeBotUsername NOTIFY stateChanged)
    Q_PROPERTY(bool syncEnabled READ syncEnabled NOTIFY stateChanged)
    Q_PROPERTY(bool adminQuarantined READ adminQuarantined NOTIFY stateChanged)
    Q_PROPERTY(QString quarantineReason READ quarantineReason NOTIFY stateChanged)
    Q_PROPERTY(int quotaHourUsed READ quotaHourUsed NOTIFY stateChanged)
    Q_PROPERTY(int quotaHourLimit READ quotaHourLimit NOTIFY stateChanged)
    Q_PROPERTY(int quotaDayUsed READ quotaDayUsed NOTIFY stateChanged)
    Q_PROPERTY(int quotaDayLimit READ quotaDayLimit NOTIFY stateChanged)
    Q_PROPERTY(int botCount READ botCount NOTIFY stateChanged)
    Q_PROPERTY(bool hasSavedUserSession READ hasSavedUserSession NOTIFY stateChanged)
    Q_PROPERTY(QVariantList botStatuses READ botStatuses NOTIFY stateChanged)
    Q_PROPERTY(int apiIdOverride READ apiIdOverride NOTIFY stateChanged)
    Q_PROPERTY(bool hasApiHashOverride READ hasApiHashOverride NOTIFY stateChanged)
    Q_PROPERTY(int cachedLibraryCount READ cachedLibraryCount NOTIFY libraryChanged)
    Q_PROPERTY(QVariantList cachedLibrary READ cachedLibrary NOTIFY libraryChanged)
    Q_PROPERTY(QString pendingVerifyCode READ pendingVerifyCode NOTIFY wizardChanged)
    Q_PROPERTY(QString consentNotice READ consentNotice NOTIFY wizardChanged)
    Q_PROPERTY(QVariantList verifyResults READ verifyResults NOTIFY wizardChanged)
    Q_PROPERTY(bool busy READ busy NOTIFY stateChanged)
    Q_PROPERTY(QString lastError READ lastError NOTIFY stateChanged)
    Q_PROPERTY(QString lastPairingCode READ lastPairingCode NOTIFY pairingChanged)
    Q_PROPERTY(QStringList lastPairingQrRows READ lastPairingQrRows NOTIFY pairingChanged)
    Q_PROPERTY(QString pairingError READ pairingError NOTIFY pairingChanged)
    Q_PROPERTY(bool autoActive READ autoActive NOTIFY autoSetupChanged)
    Q_PROPERTY(QString autoStage READ autoStage NOTIFY autoSetupChanged)
    Q_PROPERTY(QString autoMessage READ autoMessage NOTIFY autoSetupChanged)
    Q_PROPERTY(QString autoError READ autoError NOTIFY autoSetupChanged)
    Q_PROPERTY(bool autoFallbackManual READ autoFallbackManual NOTIFY autoSetupChanged)
    Q_PROPERTY(bool autoLoggedOut READ autoLoggedOut NOTIFY autoSetupChanged)
    Q_PROPERTY(QStringList autoQrRows READ autoQrRows NOTIFY autoSetupChanged)
    Q_PROPERTY(qint64 autoCreatedChannelId READ autoCreatedChannelId NOTIFY autoSetupChanged)
    Q_PROPERTY(QString autoCreatedChannelTitle READ autoCreatedChannelTitle NOTIFY autoSetupChanged)
    Q_PROPERTY(QStringList autoCreatedBotUsernames READ autoCreatedBotUsernames NOTIFY autoSetupChanged)
    Q_PROPERTY(QVariantList discoveredChannels READ discoveredChannels NOTIFY autoSetupChanged)
    Q_PROPERTY(QVariantList discoveredBots READ discoveredBots NOTIFY autoSetupChanged)
    Q_PROPERTY(bool autoReusedChannel READ autoReusedChannel NOTIFY autoSetupChanged)
    Q_PROPERTY(int autoWaitRemainingSec READ autoWaitRemainingSec NOTIFY autoSetupChanged)
    Q_PROPERTY(QStringList autoWarnings READ autoWarnings NOTIFY autoSetupChanged)
    Q_PROPERTY(bool autoBotLimitReached READ autoBotLimitReached NOTIFY autoSetupChanged)
    Q_PROPERTY(int autoDeferredBotsRemaining READ autoDeferredBotsRemaining NOTIFY autoSetupChanged)
    Q_PROPERTY(int autoFloodWaitSec READ autoFloodWaitSec NOTIFY autoSetupChanged)
    Q_PROPERTY(int pendingBotsRemaining READ pendingBotsRemaining NOTIFY botQueueChanged)
    Q_PROPERTY(int pendingBotsTarget READ pendingBotsTarget NOTIFY botQueueChanged)
    Q_PROPERTY(int pendingBotsCountdownSec READ pendingBotsCountdownSec NOTIFY botQueueChanged)
    Q_PROPERTY(QString pendingBotsReason READ pendingBotsReason NOTIFY botQueueChanged)
    Q_PROPERTY(bool pendingBotsNeedsAuth READ pendingBotsNeedsAuth NOTIFY botQueueChanged)
    Q_PROPERTY(bool pendingBotsActive READ pendingBotsActive NOTIFY botQueueChanged)

public:
    using EnsureMediaCallback = std::function<void(const QString& personalStreamUrl)>;

    explicit PersonalChannelController(AppConfigStore* config,
                                       AuroraApiClient* api,
                                       QObject* parent = nullptr);
    ~PersonalChannelController() override;

    bool sidecarRunning() const { return m_attachedToDaemon || (m_sidecar && m_sidecar->state() == QProcess::Running); }
    bool sidecarReady() const { return m_sidecarReady; }
    int sidecarPort() const { return m_sidecarPort; }
    bool linked() const { return m_linked; }
    QString routingMode() const;
    Q_INVOKABLE void setRoutingMode(const QString& mode);
    qint64 channelId() const { return m_channelId; }
    QString channelTitle() const { return m_channelTitle; }
    QString bridgeBotUsername() const { return m_bridgeBotUsername; }
    bool syncEnabled() const { return m_syncEnabled; }
    bool adminQuarantined() const { return m_adminQuarantined; }
    QString quarantineReason() const { return m_quarantineReason; }
    int quotaHourUsed() const { return m_quotaHourUsed; }
    int quotaHourLimit() const { return m_quotaHourLimit; }
    int quotaDayUsed() const { return m_quotaDayUsed; }
    int quotaDayLimit() const { return m_quotaDayLimit; }
    int botCount() const { return m_botCount; }
    bool hasSavedUserSession() const { return m_hasSavedUserSession; }
    QVariantList botStatuses() const { return m_botStatuses; }
    int apiIdOverride() const;
    bool hasApiHashOverride() const { return m_hasApiHashOverride; }
    int cachedLibraryCount() const { return m_cachedLibrary.size(); }
    QVariantList cachedLibrary() const { return m_cachedLibrary; }
    QString pendingVerifyCode() const { return m_pendingVerifyCode; }
    QString consentNotice() const { return m_consentNotice; }
    QVariantList verifyResults() const { return m_verifyResults; }
    bool busy() const { return m_busy; }
    QString lastError() const { return m_lastError; }
    QString lastPairingCode() const { return m_lastPairingCode; }
    QStringList lastPairingQrRows() const { return m_lastPairingQrRows; }
    QString pairingError() const { return m_pairingError; }
    bool autoActive() const;
    QString autoStage() const { return m_autoStage; }
    QString autoMessage() const { return m_autoMessage; }
    QString autoError() const { return m_autoError; }
    bool autoFallbackManual() const { return m_autoFallbackManual; }
    bool autoLoggedOut() const { return m_autoLoggedOut; }
    QStringList autoQrRows() const { return m_autoQrRows; }
    qint64 autoCreatedChannelId() const { return m_autoCreatedChannelId; }
    QString autoCreatedChannelTitle() const { return m_autoCreatedChannelTitle; }
    QStringList autoCreatedBotUsernames() const { return m_autoCreatedBotUsernames; }
    QVariantList discoveredChannels() const { return m_discoveredChannels; }
    QVariantList discoveredBots() const { return m_discoveredBots; }
    bool autoReusedChannel() const { return m_autoReusedChannel; }
    int autoWaitRemainingSec() const { return m_autoWaitRemainingSec; }
    QStringList autoWarnings() const { return m_autoWarnings; }
    bool autoBotLimitReached() const { return m_autoBotLimitReached; }
    int autoDeferredBotsRemaining() const { return m_autoDeferredBotsRemaining; }
    int autoFloodWaitSec() const { return m_autoFloodWaitSec; }
    int pendingBotsRemaining() const { return m_pendingBotsRemaining; }
    int pendingBotsTarget() const { return m_pendingBotsTarget; }
    int pendingBotsCountdownSec() const;
    QString pendingBotsReason() const { return m_pendingBotsReason; }
    bool pendingBotsNeedsAuth() const { return m_pendingBotsNeedsAuth; }
    bool pendingBotsActive() const { return m_pendingBotsRemaining > 0; }

    bool canRoutePersonal() const;
    QString cachedPersonalStreamUrl(qint64 sourceChannelId, int sourceMsgId) const;
    void ensureMediaForPlayback(qint64 titleId, qint64 sourceChannelId, int sourceMsgId,
                                const QString& titleHint, const QString& posterUrl,
                                bool isPrefetch, int deadlineMs, EnsureMediaCallback cb);

    Q_INVOKABLE void refreshStatus();
    Q_INVOKABLE void saveApiKeys(int apiId, const QString& apiHash);
    Q_INVOKABLE void startLink(const QString& optionalChannelRef = QString());
    Q_INVOKABLE void verifyLink(const QString& verifyCode, const QString& optionalChannelRef, bool consentAccepted);
    Q_INVOKABLE void testBotTokens(const QStringList& tokens, qint64 channelIdOverride = 0);
    Q_INVOKABLE void saveTokensAndStart(const QStringList& tokens);
    Q_INVOKABLE void mergeTokensAndStart(const QStringList& tokens);
    Q_INVOKABLE void unlinkChannel();
    Q_INVOKABLE void recoverLibraryFromPinnedIndex();
    Q_INVOKABLE void generatePairingCode(const QString& passphrase);
    Q_INVOKABLE void importPairingCode(const QString& code, const QString& passphrase);
    Q_INVOKABLE void copyPairingCode();
    Q_INVOKABLE void startAutoSetup(const QString& mode, int apiId, const QString& apiHash,
                                    const QString& phone, const QString& channelTitle,
                                    int botCount, bool consentAccepted, bool keepSession = false);
    Q_INVOKABLE void startAutoSetupWithOptions(const QString& mode, int apiId, const QString& apiHash,
                                               const QString& phone, const QString& channelTitle,
                                               int botCount, bool consentAccepted, bool keepSession,
                                               bool forceNew);
    Q_INVOKABLE void startAutoReconnectWithSavedSession(int targetBotCount, bool consentAccepted);
    Q_INVOKABLE void confirmAutoSelection(qint64 channelId, bool createNewChannel,
                                          const QString& channelTitle,
                                          const QStringList& reuseBotUsernames,
                                          int targetBotCount);
    Q_INVOKABLE void clearAutoFeedback();
    Q_INVOKABLE void addBotsAuto(int count = 1);
    Q_INVOKABLE void retryPendingBotsNow();
    Q_INVOKABLE void cancelPendingBotsQueue();
    Q_INVOKABLE void addManualBotToken(const QString& token);
    Q_INVOKABLE void removeBotAt(int index);
    Q_INVOKABLE void logoutSavedUserSession();
    Q_INVOKABLE void submitAutoCode(const QString& code);
    Q_INVOKABLE void submitAutoPassword(const QString& password);
    Q_INVOKABLE void cancelAutoSetup();
    Q_INVOKABLE void finishAutoSetup(bool consentAccepted);
    Q_INVOKABLE void ensureSidecarStarted();
    Q_INVOKABLE void stopSidecar();

    static QString sidecarExecutablePath();
    static QString parseSidecarReadyLine(const QByteArray& line, int* portOut);
    static QString formatCooldownSeconds(int totalSec);

signals:
    void stateChanged();
    void libraryChanged();
    void wizardChanged();
    void pairingChanged();
    void autoSetupChanged();
    void botQueueChanged();
    void autoSetupCompleted(qint64 channelId, const QString& channelTitle, const QStringList& botUsernames);
    void linkVerified(qint64 channelId, const QString& title);
    void pairingImported(bool ok, const QString& message);
    void toastRequested(const QString& message);

private:
    QString libraryIndexPath() const;
    void loadLibraryIndex();
    void saveLibraryIndex();
    void schedulePinnedIndexPush();
    void pushPinnedIndexToSidecar();
    void configureSidecarFromVault();
    void pollSidecarHealth();
    void requestSidecarJson(const QByteArray& method, const QString& path, const QJsonObject& body,
                            std::function<void(const QJsonObject&, const QString&)> cb);
    void requestPairingQr(const QString& code);
    void sendPendingAutoStart();
    void pollAutoSetupStatus();
    void claimAutoSetupResult();
    void onBotQueueTick();
    void schedulePendingBots(int remaining, int target, int delaySec, const QString& reason);
    void clearPendingBotsInternal(bool clearConfig);
    QString buildLocalStreamUrl(int userMsgId) const;
    void upsertLibraryEntry(qint64 mediaId, qint64 srcChId, int srcMsgId, qint64 userChId, int userMsgId,
                            const QString& title, const QString& posterUrl);

    AppConfigStore* m_config = nullptr;
    QPointer<AuroraApiClient> m_api;
    QNetworkAccessManager m_nam;
    QPointer<QProcess> m_sidecar;
    QTimer m_pinTimer;
    QTimer m_healthTimer;
    QTimer m_autoPollTimer;
    QTimer m_botQueueTimer;

    QString m_sidecarToken;
    QByteArray m_stdoutBuf;
    int m_sidecarPort = 0;
    bool m_sidecarReady = false;
    bool m_sidecarConfigured = false;
    bool m_attachedToDaemon = false;
    bool m_configurePending = false;
    bool m_busy = false;
    bool m_linked = false;
    bool m_syncEnabled = true;
    bool m_adminQuarantined = false;
    bool m_hasApiHashOverride = false;
    bool m_hasSavedUserSession = false;

    qint64 m_channelId = 0;
    QString m_channelTitle;
    QString m_bridgeBotUsername;
    QString m_quarantineReason;
    int m_quotaHourUsed = 0;
    int m_quotaHourLimit = 30;
    int m_quotaDayUsed = 0;
    int m_quotaDayLimit = 150;
    int m_botCount = 0;
    QVariantList m_botStatuses;

    QVariantList m_cachedLibrary;
    QString m_pendingVerifyCode;
    QString m_consentNotice = QStringLiteral("Videos posted to your linked private channel are automatically deduped and brand-new videos are copied once to the global AuroraPlay catalog.");
    QVariantList m_verifyResults;
    QString m_lastError;

    QString m_lastPairingCode;
    QStringList m_lastPairingQrRows;
    QString m_pendingQrCode;
    QString m_pairingError;
    QString m_lastActivePrefetchKey;

    // Phase 2 local QR / OTP auto-setup state (user session stays strictly in Go sidecar RAM!)
    QString m_autoStage = QStringLiteral("idle");
    QString m_autoMessage;
    QString m_autoError;
    bool m_autoFallbackManual = false;
    bool m_autoLoggedOut = false;
    QStringList m_autoQrRows;
    qint64 m_autoCreatedChannelId = 0;
    QString m_autoCreatedChannelTitle;
    QStringList m_autoCreatedBotUsernames;
    QVariantList m_discoveredChannels;
    QVariantList m_discoveredBots;
    bool m_autoReusedChannel = false;
    bool m_autoNeedsServerVerify = true;
    int m_autoWaitRemainingSec = 0;
    QStringList m_autoWarnings;
    bool m_autoBotLimitReached = false;
    int m_autoDeferredBotsRemaining = 0;
    int m_autoFloodWaitSec = 0;
    QString m_autoFloodReason;
    QStringList m_claimedTokens;
    bool m_autoConsent = false;
    bool m_pendingKeepSession = false;
    bool m_pendingForceNew = false;
    bool m_isQueuedBotRun = false;
    QString m_pendingAutoAction = QStringLiteral("full");
    QString m_pendingSavedSession;
    bool m_hasPendingAutoStart = false;
    QString m_pendingAutoMode;
    int m_pendingAutoApiId = 0;
    QString m_pendingAutoApiHash;
    QString m_pendingAutoPhone;
    QString m_pendingAutoTitle;
    int m_pendingAutoBotCount = 1;
    bool m_autoGotVerifyCode = false;
    bool m_autoPollBusy = false;
    bool m_autoClaimBusy = false;

    // Persisted deferred @BotFather bot-creation queue state
    int m_pendingBotsRemaining = 0;
    int m_pendingBotsTarget = 0;
    qint64 m_pendingBotsNextAt = 0;
    QString m_pendingBotsReason;
    bool m_pendingBotsNeedsAuth = false;
    int m_pendingBotsFailStreak = 0;
};
