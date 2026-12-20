#include "core/RealtimeSyncClient.hpp"
#include "core/AppConfigStore.hpp"
#include "core/AuroraApiClient.hpp"

#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QSysInfo>
#include <QUrlQuery>
#include <QUuid>

RealtimeSyncClient::RealtimeSyncClient(AppConfigStore* config, AuroraApiClient* api, QObject* parent)
    : QObject(parent),
      m_config(config),
      m_api(api) {
    m_clientId = QStringLiteral("dt-") + QUuid::createUuid().toString(QUuid::WithoutBraces).left(10);
    const QString host = QSysInfo::machineHostName().trimmed();
    m_deviceName = host.isEmpty() ? QStringLiteral("Aurora Desktop") : QStringLiteral("Aurora Desktop (%1)").arg(host.left(24));

    m_partyReconnectTimer.setSingleShot(true);
    connect(&m_partyReconnectTimer, &QTimer::timeout, this, [this]() {
        if (!m_partyCode.isEmpty()) connectPartySse();
    });

    m_handoffReconnectTimer.setSingleShot(true);
    connect(&m_handoffReconnectTimer, &QTimer::timeout, this, [this]() {
        if (m_handoffMonitorActive) connectHandoffSse();
    });
}

RealtimeSyncClient::~RealtimeSyncClient() {
    stopHandoffMonitor();
    leaveWatchParty();
}

QList<QByteArray> RealtimeSyncClient::extractSsePayloads(QByteArray* buffer) {
    QList<QByteArray> out;
    if (!buffer || buffer->isEmpty()) return out;
    buffer->replace("\r\n", "\n");
    while (true) {
        const int sep = buffer->indexOf("\n\n");
        if (sep < 0) break;
        const QByteArray frame = buffer->left(sep);
        buffer->remove(0, sep + 2);

        QByteArray joinedData;
        const QList<QByteArray> lines = frame.split('\n');
        for (const QByteArray& rawLine : lines) {
            if (rawLine.startsWith("data:")) {
                QByteArray chunk = rawLine.mid(5);
                if (chunk.startsWith(' ')) chunk.remove(0, 1);
                if (!joinedData.isEmpty()) joinedData.append('\n');
                joinedData.append(chunk);
            }
        }
        if (!joinedData.trimmed().isEmpty()) {
            out.append(joinedData);
        }
    }
    return out;
}

void RealtimeSyncClient::createWatchParty(const QString& title,
                                            qint64 titleId,
                                            const QString& streamUrl,
                                            const QString& mediaType,
                                            qint64 positionMs,
                                            bool playing) {
    if (!m_api || m_partyBusy) return;
    m_partyBusy = true;
    emit partyStateChanged();

    QJsonObject body;
    body.insert(QStringLiteral("title"), title.trimmed().isEmpty() ? QStringLiteral("Watch Party") : title.trimmed());
    body.insert(QStringLiteral("title_id"), titleId);
    body.insert(QStringLiteral("stream_url"), streamUrl);
    body.insert(QStringLiteral("media_type"), mediaType.isEmpty() ? QStringLiteral("movie") : mediaType);
    body.insert(QStringLiteral("client_id"), m_clientId);
    body.insert(QStringLiteral("position_ms"), qMax<qint64>(0, positionMs));
    body.insert(QStringLiteral("playing"), playing);

    m_api->requestMusicJson("POST", QStringLiteral("/api/app/party/rooms"), body, nullptr,
                            [this](const QVariant& data, const QString& err) {
        m_partyBusy = false;
        if (!err.isEmpty()) {
            emit partyStateChanged();
            emit toastRequested(QStringLiteral("Watch Party error: ") + err);
            return;
        }
        const QVariantMap res = data.toMap();
        const QVariantMap room = res.value(QStringLiteral("room")).toMap();
        const QString code = room.value(QStringLiteral("code")).toString().trimmed().toUpper();
        if (code.isEmpty()) {
            emit partyStateChanged();
            emit toastRequested(QStringLiteral("Failed to create Watch Party room"));
            return;
        }
        m_partyCode = code;
        m_partyRoom = room;
        m_partyMembers = qMax(1, room.value(QStringLiteral("member_count"), 1).toInt());
        m_partyChat = room.value(QStringLiteral("chat")).toList();
        m_partyRetryMs = 1500;
        emit partyStateChanged();
        emit partyChatChanged();
        connectPartySse();
        emit toastRequested(QStringLiteral("Watch Party started — Code %1").arg(code));
    });
}

void RealtimeSyncClient::joinWatchParty(const QString& rawCode) {
    const QString code = rawCode.trimmed().toUpper();
    if (!m_api || code.isEmpty() || m_partyBusy) return;
    m_partyBusy = true;
    emit partyStateChanged();

    m_api->requestMusicJson("GET", QStringLiteral("/api/app/party/") + QString::fromUtf8(QUrl::toPercentEncoding(code)),
                            QJsonValue(), nullptr, [this, code](const QVariant& data, const QString& err) {
        m_partyBusy = false;
        if (!err.isEmpty()) {
            emit partyStateChanged();
            emit toastRequested(err);
            return;
        }
        const QVariantMap room = data.toMap().value(QStringLiteral("room")).toMap();
        m_partyCode = code;
        m_partyRoom = room;
        m_partyMembers = qMax(1, room.value(QStringLiteral("member_count"), 1).toInt());
        m_partyChat = room.value(QStringLiteral("chat")).toList();
        m_partyRetryMs = 1500;
        emit partyStateChanged();
        emit partyChatChanged();
        connectPartySse();

        m_remoteApplyGuard.restart();
        emit partyRemoteSync(
            room.value(QStringLiteral("position_ms")).toLongLong(),
            room.value(QStringLiteral("playing")).toBool(),
            room.value(QStringLiteral("speed"), 1.0).toDouble());
        emit toastRequested(QStringLiteral("Joined Watch Party %1").arg(code));
    });
}

void RealtimeSyncClient::leaveWatchParty() {
    m_partyReconnectTimer.stop();
    disconnectPartySse();
    const bool wasActive = !m_partyCode.isEmpty();
    m_partyCode.clear();
    m_partyRoom.clear();
    m_partyChat.clear();
    m_partyMembers = 1;
    if (wasActive) {
        emit partyStateChanged();
        emit partyChatChanged();
    }
}

void RealtimeSyncClient::sendPartyControl(const QString& action, qint64 positionMs, bool playing, double speed) {
    if (!m_api || m_partyCode.isEmpty()) return;
    if (m_remoteApplyGuard.isValid() && m_remoteApplyGuard.elapsed() < 900 && action != QStringLiteral("seek")) {
        return;
    }
    const QString sender = (m_config && !m_config->displayName().isEmpty()) ? m_config->displayName() : QStringLiteral("Desktop");
    QJsonObject body;
    body.insert(QStringLiteral("client_id"), m_clientId);
    body.insert(QStringLiteral("sender_name"), sender);
    body.insert(QStringLiteral("action"), action);
    body.insert(QStringLiteral("position_ms"), qMax<qint64>(0, positionMs));
    body.insert(QStringLiteral("playing"), playing);
    body.insert(QStringLiteral("speed"), speed > 0.1 ? speed : 1.0);

    const QString path = QStringLiteral("/api/app/party/%1/control").arg(m_partyCode);
    m_api->requestMusicJson("POST", path, body, nullptr, nullptr);
}

void RealtimeSyncClient::sendPartyChat(const QString& message) {
    const QString clean = message.trimmed();
    if (!m_api || m_partyCode.isEmpty() || clean.isEmpty()) return;
    const QString sender = (m_config && !m_config->displayName().isEmpty()) ? m_config->displayName() : QStringLiteral("Desktop");
    QJsonObject body;
    body.insert(QStringLiteral("client_id"), m_clientId);
    body.insert(QStringLiteral("sender_name"), sender);
    body.insert(QStringLiteral("action"), QStringLiteral("chat"));
    body.insert(QStringLiteral("message"), clean);

    const QString path = QStringLiteral("/api/app/party/%1/control").arg(m_partyCode);
    m_api->requestMusicJson("POST", path, body, nullptr, nullptr);
}

void RealtimeSyncClient::connectPartySse() {
    disconnectPartySse();
    if (!m_api || m_partyCode.isEmpty()) return;

    const QString sender = (m_config && !m_config->displayName().isEmpty()) ? m_config->displayName() : QStringLiteral("Desktop");
    QUrlQuery uq;
    uq.addQueryItem(QStringLiteral("client_id"), m_clientId);
    uq.addQueryItem(QStringLiteral("name"), sender);
    const QString path = QStringLiteral("/api/app/party/%1/events?%2").arg(m_partyCode, uq.toString(QUrl::FullyEncoded));

    QNetworkReply* reply = m_api->openEventStream(path);
    m_partySseReply = reply;
    m_partySseBuf.clear();

    connect(reply, &QNetworkReply::readyRead, this, [this, reply]() {
        m_partyRetryMs = 1500;
        m_partySseBuf.append(reply->readAll());
        const QList<QByteArray> payloads = extractSsePayloads(&m_partySseBuf);
        for (const QByteArray& raw : payloads) {
            const QJsonDocument doc = QJsonDocument::fromJson(raw);
            if (doc.isObject()) {
                handlePartyEvent(doc.object().toVariantMap());
            }
        }
    });

    connect(reply, &QNetworkReply::finished, this, [this, reply]() {
        const bool isCurrent = (m_partySseReply == reply);
        if (isCurrent) m_partySseReply = nullptr;
        reply->deleteLater();
        if (isCurrent && !m_partyCode.isEmpty()) {
            m_partyReconnectTimer.start(m_partyRetryMs);
            m_partyRetryMs = qMin(15000, m_partyRetryMs * 2);
        }
    });
}

void RealtimeSyncClient::disconnectPartySse() {
    if (m_partySseReply) {
        QNetworkReply* r = m_partySseReply;
        m_partySseReply = nullptr;
        r->abort();
        r->deleteLater();
    }
    m_partySseBuf.clear();
}

void RealtimeSyncClient::handlePartyEvent(const QVariantMap& ev) {
    const QString type = ev.value(QStringLiteral("type")).toString();
    const QVariantMap room = ev.value(QStringLiteral("room")).toMap();
    if (!room.isEmpty()) {
        m_partyRoom = room;
        m_partyMembers = qMax(1, room.value(QStringLiteral("member_count"), 1).toInt());
        m_partyChat = room.value(QStringLiteral("chat")).toList();
        emit partyStateChanged();
        emit partyChatChanged();
    }
    const QString senderId = ev.value(QStringLiteral("sender_client_id")).toString();
    if (type == QStringLiteral("state") && senderId != m_clientId && !room.isEmpty()) {
        m_remoteApplyGuard.restart();
        emit partyRemoteSync(
            room.value(QStringLiteral("position_ms")).toLongLong(),
            room.value(QStringLiteral("playing")).toBool(),
            room.value(QStringLiteral("speed"), 1.0).toDouble());
    }
}

void RealtimeSyncClient::startHandoffMonitor() {
    if (!m_api || !m_config || m_config->authToken().isEmpty()) return;
    if (m_handoffMonitorActive) return;
    m_handoffMonitorActive = true;
    m_handoffRetryMs = 1500;

    m_api->requestMusicJson("GET", QStringLiteral("/api/app/handoff"), QJsonValue(), nullptr,
                            [this](const QVariant& data, const QString& err) {
        if (!err.isEmpty() || !m_handoffMonitorActive) return;
        const QVariantMap res = data.toMap();
        applyHandoffSnapshot(res.value(QStringLiteral("pending")).toMap(),
                             res.value(QStringLiteral("devices")).toList());
    });
    connectHandoffSse();
}

void RealtimeSyncClient::stopHandoffMonitor() {
    m_handoffMonitorActive = false;
    m_handoffReconnectTimer.stop();
    disconnectHandoffSse();
    if (!m_pendingHandoff.isEmpty() || !m_handoffDevices.isEmpty()) {
        m_pendingHandoff.clear();
        m_handoffDevices.clear();
        emit handoffStateChanged();
    }
}

void RealtimeSyncClient::connectHandoffSse() {
    disconnectHandoffSse();
    if (!m_api || !m_handoffMonitorActive) return;

    QUrlQuery uq;
    uq.addQueryItem(QStringLiteral("device_id"), m_clientId);
    uq.addQueryItem(QStringLiteral("device_name"), m_deviceName);
    uq.addQueryItem(QStringLiteral("platform"), QStringLiteral("desktop"));
    const QString path = QStringLiteral("/api/app/handoff/events?") + uq.toString(QUrl::FullyEncoded);

    QNetworkReply* reply = m_api->openEventStream(path);
    m_handoffSseReply = reply;
    m_handoffSseBuf.clear();

    connect(reply, &QNetworkReply::readyRead, this, [this, reply]() {
        m_handoffRetryMs = 1500;
        m_handoffSseBuf.append(reply->readAll());
        const QList<QByteArray> payloads = extractSsePayloads(&m_handoffSseBuf);
        for (const QByteArray& raw : payloads) {
            const QJsonDocument doc = QJsonDocument::fromJson(raw);
            if (doc.isObject()) {
                handleHandoffEvent(doc.object().toVariantMap());
            }
        }
    });

    connect(reply, &QNetworkReply::finished, this, [this, reply]() {
        const bool isCurrent = (m_handoffSseReply == reply);
        if (isCurrent) m_handoffSseReply = nullptr;
        reply->deleteLater();
        if (isCurrent && m_handoffMonitorActive) {
            m_handoffReconnectTimer.start(m_handoffRetryMs);
            m_handoffRetryMs = qMin(15000, m_handoffRetryMs * 2);
        }
    });
}

void RealtimeSyncClient::disconnectHandoffSse() {
    if (m_handoffSseReply) {
        QNetworkReply* r = m_handoffSseReply;
        m_handoffSseReply = nullptr;
        r->abort();
        r->deleteLater();
    }
    m_handoffSseBuf.clear();
}

void RealtimeSyncClient::handleHandoffEvent(const QVariantMap& ev) {
    const QString type = ev.value(QStringLiteral("type")).toString();
    if (type == QStringLiteral("handoff_cleared")) {
        applyHandoffSnapshot({}, ev.value(QStringLiteral("devices")).toList());
        return;
    }
    applyHandoffSnapshot(ev.value(QStringLiteral("pending")).toMap(),
                         ev.value(QStringLiteral("devices")).toList());
}

void RealtimeSyncClient::applyHandoffSnapshot(const QVariantMap& pending, const QVariantList& devices) {
    m_handoffDevices = devices;
    const QString pid = pending.value(QStringLiteral("id")).toString();
    const QString src = pending.value(QStringLiteral("source_device")).toString();
    const QString tgt = pending.value(QStringLiteral("target_device_id")).toString();

    if (pid.isEmpty() || pid == m_dismissedHandoffId || src == m_deviceName ||
        (!tgt.isEmpty() && tgt != m_clientId)) {
        m_pendingHandoff.clear();
    } else {
        m_pendingHandoff = pending;
    }
    emit handoffStateChanged();
}

void RealtimeSyncClient::sendHandoff(const QVariantMap& payload) {
    if (!m_api || !m_config || m_config->authToken().isEmpty()) {
        emit toastRequested(QStringLiteral("Sign in to hand off playback across devices"));
        return;
    }
    QVariantMap merged = payload;
    merged.insert(QStringLiteral("source_device"), m_deviceName);
    const QJsonObject obj = QJsonObject::fromVariantMap(merged);
    const QString title = merged.value(QStringLiteral("title")).toString();

    m_api->requestMusicJson("POST", QStringLiteral("/api/app/handoff"), obj, nullptr,
                            [this, title](const QVariant&, const QString& err) {
        if (!err.isEmpty()) {
            emit toastRequested(QStringLiteral("Handoff failed: ") + err);
            return;
        }
        emit toastRequested(QStringLiteral("Sent \"%1\" to your other devices").arg(title.isEmpty() ? QStringLiteral("playback") : title));
    });
}

void RealtimeSyncClient::dismissHandoff() {
    if (!m_pendingHandoff.isEmpty()) {
        m_dismissedHandoffId = m_pendingHandoff.value(QStringLiteral("id")).toString();
    }
    m_pendingHandoff.clear();
    emit handoffStateChanged();
    if (m_api) m_api->requestMusicJson("DELETE", QStringLiteral("/api/app/handoff"), QJsonValue(), nullptr, nullptr);
}

void RealtimeSyncClient::consumeHandoff() {
    if (!m_pendingHandoff.isEmpty()) {
        m_dismissedHandoffId = m_pendingHandoff.value(QStringLiteral("id")).toString();
    }
    m_pendingHandoff.clear();
    emit handoffStateChanged();
    if (m_api) m_api->requestMusicJson("DELETE", QStringLiteral("/api/app/handoff"), QJsonValue(), nullptr, nullptr);
}
