#pragma once

#include <QElapsedTimer>
#include <QNetworkReply>
#include <QObject>
#include <QPointer>
#include <QSet>
#include <QTimer>
#include <QVariantList>
#include <QVariantMap>

class AppConfigStore;
class AuroraApiClient;

class RealtimeSyncClient : public QObject {
    Q_OBJECT
    Q_PROPERTY(bool partyActive READ partyActive NOTIFY partyStateChanged)
    Q_PROPERTY(QString partyCode READ partyCode NOTIFY partyStateChanged)
    Q_PROPERTY(QVariantMap partyRoom READ partyRoom NOTIFY partyStateChanged)
    Q_PROPERTY(int partyMembers READ partyMembers NOTIFY partyStateChanged)
    Q_PROPERTY(QVariantList partyChat READ partyChat NOTIFY partyChatChanged)
    Q_PROPERTY(bool partyBusy READ partyBusy NOTIFY partyStateChanged)
    Q_PROPERTY(bool isPartyHost READ isPartyHost NOTIFY partyStateChanged)
    Q_PROPERTY(bool allowGuestControl READ allowGuestControl NOTIFY partyStateChanged)
    Q_PROPERTY(bool canControlPartyPlayback READ canControlPartyPlayback NOTIFY partyStateChanged)
    Q_PROPERTY(QVariantMap partyPreview READ partyPreview NOTIFY partyPreviewChanged)
    Q_PROPERTY(bool partyPreviewLoading READ partyPreviewLoading NOTIFY partyPreviewChanged)
    Q_PROPERTY(QString partyPreviewError READ partyPreviewError NOTIFY partyPreviewChanged)
    Q_PROPERTY(bool partyChatMuted READ partyChatMuted WRITE setPartyChatMuted NOTIFY partyChatMutedChanged)
    Q_PROPERTY(int partyUnreadCount READ partyUnreadCount NOTIFY partyUnreadChanged)

    Q_PROPERTY(bool hasPendingHandoff READ hasPendingHandoff NOTIFY handoffStateChanged)
    Q_PROPERTY(QVariantMap pendingHandoff READ pendingHandoff NOTIFY handoffStateChanged)
    Q_PROPERTY(QVariantList handoffDevices READ handoffDevices NOTIFY handoffStateChanged)
    Q_PROPERTY(QString deviceId READ deviceId CONSTANT)
    Q_PROPERTY(QString deviceName READ deviceName CONSTANT)

public:
    explicit RealtimeSyncClient(AppConfigStore* config, AuroraApiClient* api, QObject* parent = nullptr);
    ~RealtimeSyncClient() override;

    bool partyActive() const { return !m_partyCode.isEmpty(); }
    QString partyCode() const { return m_partyCode; }
    QVariantMap partyRoom() const { return m_partyRoom; }
    int partyMembers() const { return m_partyMembers; }
    QVariantList partyChat() const { return m_partyChat; }
    bool partyBusy() const { return m_partyBusy; }
    bool isPartyHost() const;
    bool allowGuestControl() const;
    bool canControlPartyPlayback() const;
    QVariantMap partyPreview() const { return m_partyPreview; }
    bool partyPreviewLoading() const { return m_partyPreviewLoading; }
    QString partyPreviewError() const { return m_partyPreviewError; }
    bool partyChatMuted() const { return m_partyChatMuted; }
    void setPartyChatMuted(bool muted);
    int partyUnreadCount() const { return m_partyUnreadCount; }

    bool hasPendingHandoff() const { return !m_pendingHandoff.isEmpty(); }
    QVariantMap pendingHandoff() const { return m_pendingHandoff; }
    QVariantList handoffDevices() const { return m_handoffDevices; }
    QString deviceId() const { return m_clientId; }
    QString deviceName() const { return m_deviceName; }

    Q_INVOKABLE void createWatchParty(const QString& title,
                                        qint64 titleId,
                                        const QString& streamUrl,
                                        const QString& mediaType,
                                        qint64 positionMs,
                                        bool playing,
                                        int msgId = 0,
                                        const QString& subtitle = QString(),
                                        const QString& posterUrl = QString(),
                                        const QString& liveChannelId = QString(),
                                        const QString& hostName = QString());
    Q_INVOKABLE static QString extractPartyCode(const QString& rawInput);
    Q_INVOKABLE void lookupWatchParty(const QString& rawInput);
    Q_INVOKABLE void clearPartyPreview();
    Q_INVOKABLE void joinWatchParty(const QString& rawInput, bool launchPlayback = false);
    Q_INVOKABLE void leaveWatchParty();
    Q_INVOKABLE void sendPartyControl(const QString& action, qint64 positionMs, bool playing, double speed = 1.0);
    Q_INVOKABLE void sendPartyHeartbeat(qint64 positionMs, bool playing, double speed = 1.0);
    Q_INVOKABLE void sendPartyMediaChange(const QVariantMap& mediaMeta);
    Q_INVOKABLE void toggleGuestControl(bool allow);
    Q_INVOKABLE void requestPartySync();
    Q_INVOKABLE void sendPartyChat(const QString& message);
    Q_INVOKABLE void markPartyChatRead();
    Q_INVOKABLE void setPartyChatOpen(bool open);

    Q_INVOKABLE void startHandoffMonitor();
    Q_INVOKABLE void stopHandoffMonitor();
    Q_INVOKABLE void sendHandoff(const QVariantMap& payload);
    Q_INVOKABLE void dismissHandoff();
    Q_INVOKABLE void consumeHandoff();

    static QList<QByteArray> extractSsePayloads(QByteArray* buffer);

signals:
    void partyStateChanged();
    void partyChatChanged();
    void partyPreviewChanged();
    void partyChatMutedChanged();
    void partyUnreadChanged();
    void partyRemoteSync(qint64 positionMs, bool playing, double speed);
    void partyRemoteSyncEvent(const QVariantMap& event);
    void partyFloatingChatBubble(const QString& senderName, const QString& message, const QString& id);
    void partyLaunchMediaRequested(const QVariantMap& room);
    void handoffStateChanged();
    void toastRequested(const QString& msg);

private:
    QString currentSenderName() const;
    void seedSeenChatIds(const QVariantList& chatList);
    void connectPartySse();
    void disconnectPartySse();
    void handlePartyEvent(const QVariantMap& ev);

    void connectHandoffSse();
    void disconnectHandoffSse();
    void handleHandoffEvent(const QVariantMap& ev);
    void applyHandoffSnapshot(const QVariantMap& pending, const QVariantList& devices);

    AppConfigStore* m_config = nullptr;
    QPointer<AuroraApiClient> m_api;
    QString m_clientId;
    QString m_deviceName;
    QString m_displaySender;
    bool m_shuttingDown = false;

    bool m_partyBusy = false;
    QString m_partyCode;
    QVariantMap m_partyRoom;
    int m_partyMembers = 1;
    QVariantList m_partyChat;
    QSet<QString> m_seenChatIds;
    qint64 m_lastPartySeq = 0;
    QVariantMap m_partyPreview;
    bool m_partyPreviewLoading = false;
    QString m_partyPreviewError;
    quint64 m_previewSeq = 0;
    bool m_partyChatMuted = false;
    bool m_partyChatOpen = false;
    int m_partyUnreadCount = 0;
    QPointer<QNetworkReply> m_partySseReply;
    QByteArray m_partySseBuf;
    QTimer m_partyReconnectTimer;
    QTimer m_partyWatchdogTimer;
    int m_partyRetryMs = 1500;
    QElapsedTimer m_remoteApplyGuard;

    bool m_handoffMonitorActive = false;
    QVariantMap m_pendingHandoff;
    QVariantList m_handoffDevices;
    QString m_dismissedHandoffId;
    QPointer<QNetworkReply> m_handoffSseReply;
    QByteArray m_handoffSseBuf;
    QTimer m_handoffReconnectTimer;
    QTimer m_handoffWatchdogTimer;
    int m_handoffRetryMs = 1500;
};
