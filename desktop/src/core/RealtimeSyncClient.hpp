#pragma once

#include <QElapsedTimer>
#include <QNetworkReply>
#include <QObject>
#include <QPointer>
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
                                        bool playing);
    Q_INVOKABLE void joinWatchParty(const QString& code);
    Q_INVOKABLE void leaveWatchParty();
    Q_INVOKABLE void sendPartyControl(const QString& action, qint64 positionMs, bool playing, double speed = 1.0);
    Q_INVOKABLE void sendPartyChat(const QString& message);

    Q_INVOKABLE void startHandoffMonitor();
    Q_INVOKABLE void stopHandoffMonitor();
    Q_INVOKABLE void sendHandoff(const QVariantMap& payload);
    Q_INVOKABLE void dismissHandoff();
    Q_INVOKABLE void consumeHandoff();

    static QList<QByteArray> extractSsePayloads(QByteArray* buffer);

signals:
    void partyStateChanged();
    void partyChatChanged();
    void partyRemoteSync(qint64 positionMs, bool playing, double speed);
    void handoffStateChanged();
    void toastRequested(const QString& msg);

private:
    void connectPartySse();
    void disconnectPartySse();
    void handlePartyEvent(const QVariantMap& ev);

    void connectHandoffSse();
    void disconnectHandoffSse();
    void handleHandoffEvent(const QVariantMap& ev);
    void applyHandoffSnapshot(const QVariantMap& pending, const QVariantList& devices);

    AppConfigStore* m_config = nullptr;
    AuroraApiClient* m_api = nullptr;
    QString m_clientId;
    QString m_deviceName;
    QString m_displaySender;

    bool m_partyBusy = false;
    QString m_partyCode;
    QVariantMap m_partyRoom;
    int m_partyMembers = 1;
    QVariantList m_partyChat;
    QPointer<QNetworkReply> m_partySseReply;
    QByteArray m_partySseBuf;
    QTimer m_partyReconnectTimer;
    int m_partyRetryMs = 1500;
    QElapsedTimer m_remoteApplyGuard;

    bool m_handoffMonitorActive = false;
    QVariantMap m_pendingHandoff;
    QVariantList m_handoffDevices;
    QString m_dismissedHandoffId;
    QPointer<QNetworkReply> m_handoffSseReply;
    QByteArray m_handoffSseBuf;
    QTimer m_handoffReconnectTimer;
    int m_handoffRetryMs = 1500;
};
