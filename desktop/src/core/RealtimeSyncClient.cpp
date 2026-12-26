#include "core/RealtimeSyncClient.hpp"
#include "core/AppConfigStore.hpp"
#include "core/AuroraApiClient.hpp"

#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QRegularExpression>
#include <QSysInfo>
#include <QUrlQuery>
#include <QUuid>

namespace {
constexpr qint64 kMaxSseBufBytes = 1024LL * 1024LL;
constexpr int kSseWatchdogMs = 45000;
constexpr int kRemoteApplyGuardMs = 1500;

bool bufferHasCompleteSseComment(const QByteArray& rawBuf) {
    QByteArray normalized = rawBuf;
    normalized.replace("\r\n", "\n");
    int pos = 0;
    while (true) {
        const int sep = normalized.indexOf("\n\n", pos);
        if (sep < 0) break;
        const QByteArray frame = normalized.mid(pos, sep - pos);
        const QList<QByteArray> lines = frame.split('\n');
        for (const QByteArray& line : lines) {
            if (line.startsWith(':')) return true;
        }
        pos = sep + 2;
    }
    return false;
}
} // namespace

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

    m_partyWatchdogTimer.setSingleShot(true);
    connect(&m_partyWatchdogTimer, &QTimer::timeout, this, [this]() {
        if (!m_partySseReply) return;
        qWarning("[Sync] Party SSE 45s read watchdog expired; reconnecting");
        disconnectPartySse();
        if (!m_partyCode.isEmpty()) {
            m_partyReconnectTimer.start(m_partyRetryMs);
            m_partyRetryMs = qMin(15000, m_partyRetryMs * 2);
        }
    });

    m_handoffReconnectTimer.setSingleShot(true);
    connect(&m_handoffReconnectTimer, &QTimer::timeout, this, [this]() {
        if (m_handoffMonitorActive) connectHandoffSse();
    });

    m_handoffWatchdogTimer.setSingleShot(true);
    connect(&m_handoffWatchdogTimer, &QTimer::timeout, this, [this]() {
        if (!m_handoffSseReply) return;
        qWarning("[Sync] Handoff SSE 45s read watchdog expired; reconnecting");
        disconnectHandoffSse();
        if (m_handoffMonitorActive) {
            m_handoffReconnectTimer.start(m_handoffRetryMs);
            m_handoffRetryMs = qMin(15000, m_handoffRetryMs * 2);
        }
    });
}

RealtimeSyncClient::~RealtimeSyncClient() {
    m_shuttingDown = true;
    stopHandoffMonitor();
    leaveWatchParty();
}

QString RealtimeSyncClient::currentSenderName() const {
    if (m_config) {
        if (!m_config->displayName().trimmed().isEmpty()) {
            return m_config->displayName().trimmed();
        }
        if (!m_config->username().trimmed().isEmpty()) {
            return m_config->username().trimmed();
        }
    }
    return QStringLiteral("Desktop");
}

bool RealtimeSyncClient::isPartyHost() const {
    return !m_partyCode.isEmpty() && !m_clientId.isEmpty() &&
           m_partyRoom.value(QStringLiteral("host_client_id")).toString() == m_clientId;
}

bool RealtimeSyncClient::allowGuestControl() const {
    return m_partyRoom.value(QStringLiteral("allow_guest_control"), false).toBool();
}

bool RealtimeSyncClient::canControlPartyPlayback() const {
    return partyActive() && (isPartyHost() || allowGuestControl());
}

void RealtimeSyncClient::setPartyChatMuted(bool muted) {
    if (m_partyChatMuted != muted) {
        m_partyChatMuted = muted;
        emit partyChatMutedChanged();
    }
}

QString RealtimeSyncClient::extractPartyCode(const QString& rawInput) {
    const QString trimmed = rawInput.trimmed();
    if (trimmed.isEmpty()) return {};

    static const QRegularExpression queryParamRe(
        QStringLiteral("(?:^|[?&#\\s])(?:party|code|room)=([A-Za-z0-9]{4,12})"),
        QRegularExpression::CaseInsensitiveOption);
    const QRegularExpressionMatch qMatch = queryParamRe.match(trimmed);
    if (qMatch.hasMatch()) {
        return qMatch.captured(1).toUpper();
    }

    const bool looksLikeUrl = trimmed.contains(QStringLiteral("://")) ||
                              trimmed.startsWith(QLatin1Char('/')) ||
                              trimmed.contains(QLatin1Char('?'));
    if (looksLikeUrl) {
        const QString urlCandidate = trimmed.startsWith(QLatin1Char('?'))
                                         ? (QStringLiteral("https://local/") + trimmed)
                                         : trimmed;
        const QUrl url(urlCandidate);
        if (url.isValid()) {
            static const QRegularExpression codeOnlyRe(QStringLiteral("^[A-Za-z0-9]{4,12}$"));
            const QUrlQuery uq(url);
            for (const QString& key : {QStringLiteral("party"), QStringLiteral("code"), QStringLiteral("room")}) {
                const QString val = uq.queryItemValue(key).trimmed();
                if (codeOnlyRe.match(val).hasMatch()) {
                    return val.toUpper();
                }
            }
            const QStringList segs = url.path().split(QLatin1Char('/'), Qt::SkipEmptyParts);
            if (segs.size() >= 2 && segs.at(segs.size() - 2).compare(QStringLiteral("party"), Qt::CaseInsensitive) == 0) {
                const QString cand = segs.last().trimmed();
                if (codeOnlyRe.match(cand).hasMatch()) {
                    return cand.toUpper();
                }
            }
            if (url.scheme().compare(QStringLiteral("auroraplay"), Qt::CaseInsensitive) == 0 &&
                url.host().compare(QStringLiteral("party"), Qt::CaseInsensitive) == 0 &&
                !segs.isEmpty()) {
                const QString cand = segs.last().trimmed();
                if (codeOnlyRe.match(cand).hasMatch()) {
                    return cand.toUpper();
                }
            }
        }
        return {};
    }

    QString compact = trimmed;
    compact.remove(QLatin1Char(' '));
    compact.remove(QLatin1Char('-'));
    static const QRegularExpression rawCodeRe(QStringLiteral("^[A-Za-z0-9]{6}$"));
    if (rawCodeRe.match(compact).hasMatch()) {
        return compact.toUpper();
    }
    static const QRegularExpression flexCodeRe(QStringLiteral("^[A-Za-z0-9]{4,12}$"));
    if (flexCodeRe.match(trimmed).hasMatch()) {
        return trimmed.toUpper();
    }
    return {};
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

void RealtimeSyncClient::seedSeenChatIds(const QVariantList& chatList) {
    for (const QVariant& cv : chatList) {
        const QVariantMap m = cv.toMap();
        QString msgId = m.value(QStringLiteral("id")).toString();
        if (msgId.isEmpty()) {
            msgId = m.value(QStringLiteral("client_id")).toString() + QLatin1Char('|') +
                    m.value(QStringLiteral("created_at")).toString() + QLatin1Char('|') +
                    m.value(QStringLiteral("message")).toString();
        }
        if (!msgId.isEmpty()) {
            m_seenChatIds.insert(msgId);
        }
    }
}

void RealtimeSyncClient::createWatchParty(const QString& title,
                                            qint64 titleId,
                                            const QString& streamUrl,
                                            const QString& mediaType,
                                            qint64 positionMs,
                                            bool playing,
                                            int msgId,
                                            const QString& subtitle,
                                            const QString& posterUrl,
                                            const QString& liveChannelId,
                                            const QString& hostName) {
    if (!m_api || m_partyBusy) return;
    m_partyBusy = true;
    emit partyStateChanged();

    const QString effectiveHostName = hostName.trimmed().isEmpty() ? currentSenderName() : hostName.trimmed();
    QJsonObject body;
    body.insert(QStringLiteral("title"), title.trimmed().isEmpty() ? QStringLiteral("Watch Party") : title.trimmed());
    body.insert(QStringLiteral("title_id"), titleId);
    body.insert(QStringLiteral("stream_url"), streamUrl);
    body.insert(QStringLiteral("media_type"), mediaType.isEmpty() ? QStringLiteral("movie") : mediaType);
    body.insert(QStringLiteral("client_id"), m_clientId);
    body.insert(QStringLiteral("host_name"), effectiveHostName);
    body.insert(QStringLiteral("position_ms"), qMax<qint64>(0, positionMs));
    body.insert(QStringLiteral("playing"), playing);
    body.insert(QStringLiteral("allow_guest_control"), false);
    if (msgId > 0) body.insert(QStringLiteral("msg_id"), msgId);
    if (!subtitle.trimmed().isEmpty()) body.insert(QStringLiteral("subtitle"), subtitle.trimmed());
    if (!posterUrl.trimmed().isEmpty()) body.insert(QStringLiteral("poster_url"), posterUrl.trimmed());
    if (!liveChannelId.trimmed().isEmpty()) body.insert(QStringLiteral("live_channel_id"), liveChannelId.trimmed());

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
        m_lastPartySeq = room.value(QStringLiteral("seq")).toLongLong();
        m_seenChatIds.clear();
        seedSeenChatIds(m_partyChat);
        m_partyUnreadCount = 0;
        m_partyRetryMs = 1500;
        emit partyStateChanged();
        emit partyChatChanged();
        emit partyUnreadChanged();
        connectPartySse();
        emit toastRequested(QStringLiteral("Watch Party started \u2014 Code %1").arg(code));
    }, this);
}

void RealtimeSyncClient::lookupWatchParty(const QString& rawInput) {
    if (!m_api) return;
    const QString code = extractPartyCode(rawInput);
    if (code.isEmpty()) {
        ++m_previewSeq;
        m_partyPreview.clear();
        m_partyPreviewLoading = false;
        m_partyPreviewError = rawInput.trimmed().isEmpty()
                                  ? QString()
                                  : QStringLiteral("Enter a valid 6-character room code or invite link");
        emit partyPreviewChanged();
        return;
    }

    m_partyPreviewLoading = true;
    m_partyPreviewError.clear();
    emit partyPreviewChanged();

    m_api->requestMusicJson("GET", QStringLiteral("/api/app/party/") + QString::fromUtf8(QUrl::toPercentEncoding(code)),
                            QJsonValue(), &m_previewSeq, [this](const QVariant& data, const QString& err) {
        m_partyPreviewLoading = false;
        if (!err.isEmpty()) {
            m_partyPreview.clear();
            m_partyPreviewError = err;
            emit partyPreviewChanged();
            return;
        }
        const QVariantMap room = data.toMap().value(QStringLiteral("room")).toMap();
        if (room.isEmpty()) {
            m_partyPreview.clear();
            m_partyPreviewError = QStringLiteral("Watch Party room not found");
        } else {
            m_partyPreview = room;
            m_partyPreviewError.clear();
        }
        emit partyPreviewChanged();
    }, this);
}

void RealtimeSyncClient::clearPartyPreview() {
    ++m_previewSeq;
    const bool hadAny = !m_partyPreview.isEmpty() || m_partyPreviewLoading || !m_partyPreviewError.isEmpty();
    m_partyPreview.clear();
    m_partyPreviewLoading = false;
    m_partyPreviewError.clear();
    if (hadAny) emit partyPreviewChanged();
}

void RealtimeSyncClient::joinWatchParty(const QString& rawInput, bool launchPlayback) {
    const QString code = extractPartyCode(rawInput);
    if (code.isEmpty()) {
        if (!rawInput.trimmed().isEmpty()) {
            emit toastRequested(QStringLiteral("Enter a valid 6-character room code or invite link"));
        }
        return;
    }
    if (!m_api || m_partyBusy) return;
    if (!m_partyCode.isEmpty() && m_partyCode != code) {
        leaveWatchParty();
    }

    m_partyBusy = true;
    emit partyStateChanged();

    m_api->requestMusicJson("GET", QStringLiteral("/api/app/party/") + QString::fromUtf8(QUrl::toPercentEncoding(code)),
                            QJsonValue(), nullptr, [this, code, launchPlayback](const QVariant& data, const QString& err) {
        m_partyBusy = false;
        if (!err.isEmpty()) {
            emit partyStateChanged();
            emit toastRequested(err);
            return;
        }
        const QVariantMap room = data.toMap().value(QStringLiteral("room")).toMap();
        if (room.isEmpty()) {
            emit partyStateChanged();
            emit toastRequested(QStringLiteral("Watch Party room not found"));
            return;
        }
        const QString resolvedCode = room.value(QStringLiteral("code")).toString().trimmed().toUpper();
        m_partyCode = resolvedCode.isEmpty() ? code : resolvedCode;
        m_partyRoom = room;
        m_partyMembers = qMax(1, room.value(QStringLiteral("member_count"), 1).toInt());
        m_partyChat = room.value(QStringLiteral("chat")).toList();
        m_lastPartySeq = room.value(QStringLiteral("seq")).toLongLong();
        m_seenChatIds.clear();
        seedSeenChatIds(m_partyChat);
        m_partyUnreadCount = 0;
        m_partyRetryMs = 1500;
        m_partyPreview = room;
        m_partyPreviewLoading = false;
        m_partyPreviewError.clear();
        emit partyPreviewChanged();
        emit partyStateChanged();
        emit partyChatChanged();
        emit partyUnreadChanged();
        connectPartySse();

        m_remoteApplyGuard.restart();
        if (launchPlayback) {
            emit partyLaunchMediaRequested(room);
        } else {
            const qint64 posMs = room.value(QStringLiteral("position_ms")).toLongLong();
            const bool playing = room.value(QStringLiteral("playing")).toBool();
            const double speed = room.value(QStringLiteral("speed"), 1.0).toDouble();
            emit partyRemoteSync(posMs, playing, speed);
            QVariantMap joinEv;
            joinEv.insert(QStringLiteral("type"), QStringLiteral("state"));
            joinEv.insert(QStringLiteral("action"), QStringLiteral("join"));
            joinEv.insert(QStringLiteral("room"), room);
            emit partyRemoteSyncEvent(joinEv);
        }
        emit toastRequested(QStringLiteral("Joined Watch Party %1").arg(m_partyCode));
    }, this);
}

void RealtimeSyncClient::leaveWatchParty() {
    m_partyReconnectTimer.stop();
    m_partyWatchdogTimer.stop();
    disconnectPartySse();

    const QString leavingCode = m_partyCode;
    const bool wasActive = !leavingCode.isEmpty();
    const bool hadUnread = m_partyUnreadCount != 0;

    if (!m_shuttingDown && m_api && !leavingCode.isEmpty()) {
        QJsonObject body;
        body.insert(QStringLiteral("client_id"), m_clientId);
        body.insert(QStringLiteral("sender_name"), currentSenderName());
        body.insert(QStringLiteral("action"), QStringLiteral("leave"));
        m_api->requestMusicJson("POST",
                                QStringLiteral("/api/app/party/%1/control").arg(QString::fromUtf8(QUrl::toPercentEncoding(leavingCode))),
                                body, nullptr, nullptr, this);
    }

    m_partyBusy = false;
    m_partyCode.clear();
    m_partyRoom.clear();
    m_partyChat.clear();
    m_seenChatIds.clear();
    m_partyMembers = 1;
    m_lastPartySeq = 0;
    m_partyUnreadCount = 0;
    m_partyChatOpen = false;
    if (wasActive) {
        emit partyStateChanged();
        emit partyChatChanged();
    }
    if (hadUnread) {
        emit partyUnreadChanged();
    }
}

void RealtimeSyncClient::sendPartyControl(const QString& action, qint64 positionMs, bool playing, double speed) {
    if (!m_api || m_partyCode.isEmpty()) return;
    const QString normAct = action.trimmed().toLower();
    const bool isNonPlayback = (normAct == QStringLiteral("chat") ||
                                normAct == QStringLiteral("react") ||
                                normAct == QStringLiteral("presence") ||
                                normAct == QStringLiteral("leave"));
    if (!isNonPlayback && !canControlPartyPlayback()) {
        return;
    }
    if (!isNonPlayback && m_remoteApplyGuard.isValid() &&
        m_remoteApplyGuard.elapsed() < kRemoteApplyGuardMs &&
        normAct != QStringLiteral("seek")) {
        return;
    }
    QJsonObject body;
    body.insert(QStringLiteral("client_id"), m_clientId);
    body.insert(QStringLiteral("sender_name"), currentSenderName());
    body.insert(QStringLiteral("action"), action);
    body.insert(QStringLiteral("position_ms"), qMax<qint64>(0, positionMs));
    body.insert(QStringLiteral("playing"), playing);
    body.insert(QStringLiteral("speed"), speed > 0.1 ? speed : 1.0);

    const QString path = QStringLiteral("/api/app/party/%1/control").arg(QString::fromUtf8(QUrl::toPercentEncoding(m_partyCode)));
    m_api->requestMusicJson("POST", path, body, nullptr, [this](const QVariant& data, const QString& err) {
        if (!err.isEmpty()) {
            if (err.contains(QStringLiteral("not found"), Qt::CaseInsensitive)) {
                leaveWatchParty();
                emit toastRequested(QStringLiteral("Watch Party room ended"));
            } else {
                emit toastRequested(err);
            }
            return;
        }
        const QVariantMap ev = data.toMap().value(QStringLiteral("event")).toMap();
        if (!ev.isEmpty()) {
            handlePartyEvent(ev);
        }
    }, this);
}

void RealtimeSyncClient::sendPartyHeartbeat(qint64 positionMs, bool playing, double speed) {
    if (!m_api || m_partyCode.isEmpty() || !isPartyHost()) return;
    QJsonObject body;
    body.insert(QStringLiteral("client_id"), m_clientId);
    body.insert(QStringLiteral("sender_name"), currentSenderName());
    body.insert(QStringLiteral("action"), QStringLiteral("heartbeat"));
    body.insert(QStringLiteral("position_ms"), qMax<qint64>(0, positionMs));
    body.insert(QStringLiteral("playing"), playing);
    body.insert(QStringLiteral("speed"), speed > 0.1 ? speed : 1.0);

    const QString path = QStringLiteral("/api/app/party/%1/control").arg(QString::fromUtf8(QUrl::toPercentEncoding(m_partyCode)));
    m_api->requestMusicJson("POST", path, body, nullptr, [this](const QVariant& data, const QString& err) {
        if (!err.isEmpty()) {
            if (err.contains(QStringLiteral("not found"), Qt::CaseInsensitive)) {
                leaveWatchParty();
                emit toastRequested(QStringLiteral("Watch Party room ended"));
            }
            return;
        }
        const QVariantMap ev = data.toMap().value(QStringLiteral("event")).toMap();
        if (!ev.isEmpty()) {
            handlePartyEvent(ev);
        }
    }, this);
}

void RealtimeSyncClient::sendPartyMediaChange(const QVariantMap& mediaMeta) {
    if (!m_api || m_partyCode.isEmpty() || !canControlPartyPlayback()) return;
    QJsonObject body;
    body.insert(QStringLiteral("client_id"), m_clientId);
    body.insert(QStringLiteral("sender_name"), currentSenderName());
    body.insert(QStringLiteral("action"), QStringLiteral("media"));
    if (mediaMeta.contains(QStringLiteral("title"))) {
        body.insert(QStringLiteral("title"), mediaMeta.value(QStringLiteral("title")).toString());
    }
    if (mediaMeta.contains(QStringLiteral("subtitle"))) {
        body.insert(QStringLiteral("subtitle"), mediaMeta.value(QStringLiteral("subtitle")).toString());
    }
    if (mediaMeta.contains(QStringLiteral("poster_url"))) {
        body.insert(QStringLiteral("poster_url"), mediaMeta.value(QStringLiteral("poster_url")).toString());
    }
    if (mediaMeta.contains(QStringLiteral("title_id"))) {
        body.insert(QStringLiteral("title_id"), mediaMeta.value(QStringLiteral("title_id")).toLongLong());
    }
    if (mediaMeta.contains(QStringLiteral("msg_id"))) {
        body.insert(QStringLiteral("msg_id"), mediaMeta.value(QStringLiteral("msg_id")).toInt());
    }
    if (mediaMeta.contains(QStringLiteral("live_channel_id"))) {
        body.insert(QStringLiteral("live_channel_id"), mediaMeta.value(QStringLiteral("live_channel_id")).toString());
    }
    if (mediaMeta.contains(QStringLiteral("stream_url"))) {
        body.insert(QStringLiteral("stream_url"), mediaMeta.value(QStringLiteral("stream_url")).toString());
    }
    if (mediaMeta.contains(QStringLiteral("media_type"))) {
        body.insert(QStringLiteral("media_type"), mediaMeta.value(QStringLiteral("media_type")).toString());
    }
    body.insert(QStringLiteral("position_ms"), qMax<qint64>(0, mediaMeta.value(QStringLiteral("position_ms"), 0).toLongLong()));
    if (mediaMeta.contains(QStringLiteral("playing"))) {
        body.insert(QStringLiteral("playing"), mediaMeta.value(QStringLiteral("playing")).toBool());
    }
    const double spd = mediaMeta.value(QStringLiteral("speed"), 1.0).toDouble();
    body.insert(QStringLiteral("speed"), spd > 0.1 ? spd : 1.0);

    m_remoteApplyGuard.restart();
    const QString path = QStringLiteral("/api/app/party/%1/control").arg(QString::fromUtf8(QUrl::toPercentEncoding(m_partyCode)));
    m_api->requestMusicJson("POST", path, body, nullptr, [this](const QVariant& data, const QString& err) {
        if (!err.isEmpty()) {
            if (err.contains(QStringLiteral("not found"), Qt::CaseInsensitive)) {
                leaveWatchParty();
                emit toastRequested(QStringLiteral("Watch Party room ended"));
            } else {
                emit toastRequested(err);
            }
            return;
        }
        const QVariantMap ev = data.toMap().value(QStringLiteral("event")).toMap();
        if (!ev.isEmpty()) {
            handlePartyEvent(ev);
        }
    }, this);
}

void RealtimeSyncClient::toggleGuestControl(bool allow) {
    if (!m_api || m_partyCode.isEmpty() || !isPartyHost()) return;
    QJsonObject body;
    body.insert(QStringLiteral("client_id"), m_clientId);
    body.insert(QStringLiteral("sender_name"), currentSenderName());
    body.insert(QStringLiteral("action"), QStringLiteral("set_guest_control"));
    body.insert(QStringLiteral("allow_guest_control"), allow);

    const QString path = QStringLiteral("/api/app/party/%1/control").arg(QString::fromUtf8(QUrl::toPercentEncoding(m_partyCode)));
    m_api->requestMusicJson("POST", path, body, nullptr, [this](const QVariant& data, const QString& err) {
        if (!err.isEmpty()) {
            emit toastRequested(err);
            return;
        }
        const QVariantMap ev = data.toMap().value(QStringLiteral("event")).toMap();
        if (!ev.isEmpty()) {
            handlePartyEvent(ev);
        }
    }, this);
}

void RealtimeSyncClient::requestPartySync() {
    if (!m_api || m_partyCode.isEmpty()) return;
    const QString code = m_partyCode;
    m_api->requestMusicJson("GET", QStringLiteral("/api/app/party/") + QString::fromUtf8(QUrl::toPercentEncoding(code)),
                            QJsonValue(), nullptr, [this, code](const QVariant& data, const QString& err) {
        if (m_partyCode != code) return;
        if (!err.isEmpty()) {
            if (err.contains(QStringLiteral("not found"), Qt::CaseInsensitive)) {
                leaveWatchParty();
                emit toastRequested(QStringLiteral("Watch Party room ended"));
            } else {
                emit toastRequested(err);
            }
            return;
        }
        const QVariantMap room = data.toMap().value(QStringLiteral("room")).toMap();
        if (room.isEmpty()) return;
        const qint64 roomSeq = room.value(QStringLiteral("seq")).toLongLong();
        if (roomSeq > m_lastPartySeq) {
            m_lastPartySeq = roomSeq;
        }
        m_partyRoom = room;
        m_partyMembers = qMax(1, room.value(QStringLiteral("member_count"), 1).toInt());
        m_partyChat = room.value(QStringLiteral("chat")).toList();
        seedSeenChatIds(m_partyChat);
        emit partyStateChanged();
        emit partyChatChanged();

        m_remoteApplyGuard.restart();
        const qint64 posMs = room.value(QStringLiteral("position_ms")).toLongLong();
        const bool playing = room.value(QStringLiteral("playing")).toBool();
        const double speed = room.value(QStringLiteral("speed"), 1.0).toDouble();
        emit partyRemoteSync(posMs, playing, speed);

        QVariantMap syncEv;
        syncEv.insert(QStringLiteral("type"), QStringLiteral("state"));
        syncEv.insert(QStringLiteral("action"), QStringLiteral("resync"));
        syncEv.insert(QStringLiteral("room"), room);
        emit partyRemoteSyncEvent(syncEv);
    }, this);
}

void RealtimeSyncClient::sendPartyChat(const QString& message) {
    const QString clean = message.trimmed();
    if (!m_api || m_partyCode.isEmpty() || clean.isEmpty()) return;
    QJsonObject body;
    body.insert(QStringLiteral("client_id"), m_clientId);
    body.insert(QStringLiteral("sender_name"), currentSenderName());
    body.insert(QStringLiteral("action"), QStringLiteral("chat"));
    body.insert(QStringLiteral("message"), clean);

    const QString path = QStringLiteral("/api/app/party/%1/control").arg(QString::fromUtf8(QUrl::toPercentEncoding(m_partyCode)));
    m_api->requestMusicJson("POST", path, body, nullptr, [this](const QVariant& data, const QString& err) {
        if (!err.isEmpty()) {
            if (err.contains(QStringLiteral("not found"), Qt::CaseInsensitive)) {
                leaveWatchParty();
                emit toastRequested(QStringLiteral("Watch Party room ended"));
            } else {
                emit toastRequested(err);
            }
            return;
        }
        const QVariantMap ev = data.toMap().value(QStringLiteral("event")).toMap();
        if (!ev.isEmpty()) {
            handlePartyEvent(ev);
        }
    }, this);
}

void RealtimeSyncClient::markPartyChatRead() {
    seedSeenChatIds(m_partyChat);
    if (m_partyUnreadCount != 0) {
        m_partyUnreadCount = 0;
        emit partyUnreadChanged();
    }
}

void RealtimeSyncClient::setPartyChatOpen(bool open) {
    m_partyChatOpen = open;
    if (open) {
        markPartyChatRead();
    }
}

void RealtimeSyncClient::connectPartySse() {
    disconnectPartySse();
    if (!m_api || m_partyCode.isEmpty()) return;

    QUrlQuery uq;
    uq.addQueryItem(QStringLiteral("client_id"), m_clientId);
    uq.addQueryItem(QStringLiteral("name"), currentSenderName());
    const QString path = QStringLiteral("/api/app/party/%1/events?%2").arg(QString::fromUtf8(QUrl::toPercentEncoding(m_partyCode)), uq.toString(QUrl::FullyEncoded));

    QNetworkReply* reply = m_api->openEventStream(path);
    m_partySseReply = reply;
    m_partySseBuf.clear();
    m_partyWatchdogTimer.start(kSseWatchdogMs);

    connect(reply, &QNetworkReply::readyRead, this, [this, reply]() {
        if (!reply->isOpen() || !reply->isReadable()) return;
        const QByteArray chunk = reply->readAll();
        if (chunk.isEmpty()) return;
        m_partyWatchdogTimer.start(kSseWatchdogMs);

        const int status = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
        if (status >= 400) {
            return;
        }

        m_partySseBuf.append(chunk);
        if (m_partySseBuf.size() > kMaxSseBufBytes) {
            qWarning("[Sync] Party SSE buffer exceeded 1 MiB; reconnecting");
            disconnectPartySse();
            if (!m_partyCode.isEmpty()) {
                m_partyReconnectTimer.start(m_partyRetryMs);
                m_partyRetryMs = qMin(15000, m_partyRetryMs * 2);
            }
            return;
        }

        const bool hadCommentFrame = (status == 200) && bufferHasCompleteSseComment(m_partySseBuf);
        const QList<QByteArray> payloads = extractSsePayloads(&m_partySseBuf);
        bool parsedValidEvent = false;
        for (const QByteArray& raw : payloads) {
            const QJsonDocument doc = QJsonDocument::fromJson(raw);
            if (doc.isObject()) {
                parsedValidEvent = true;
                handlePartyEvent(doc.object().toVariantMap());
            }
        }
        if (status == 200 && (parsedValidEvent || hadCommentFrame)) {
            m_partyRetryMs = 1500;
        }
    });

    connect(reply, &QNetworkReply::finished, this, [this, reply]() {
        const bool isCurrent = (m_partySseReply == reply);
        if (isCurrent) {
            m_partySseReply = nullptr;
            m_partyWatchdogTimer.stop();
        }
        const int status = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
        const QNetworkReply::NetworkError netErr = reply->error();
        reply->deleteLater();
        if (!isCurrent || m_partyCode.isEmpty()) return;
        if (status == 404 || netErr == QNetworkReply::ContentNotFoundError) {
            leaveWatchParty();
            emit toastRequested(QStringLiteral("Watch Party room ended"));
            return;
        }
        if (status == 401 || status == 403 ||
            netErr == QNetworkReply::AuthenticationRequiredError ||
            netErr == QNetworkReply::ContentAccessDenied) {
            qWarning("[Sync] Party SSE stopped on HTTP %d", status);
            return;
        }
        m_partyReconnectTimer.start(m_partyRetryMs);
        m_partyRetryMs = qMin(15000, m_partyRetryMs * 2);
    });
}

void RealtimeSyncClient::disconnectPartySse() {
    m_partyWatchdogTimer.stop();
    if (m_partySseReply) {
        QNetworkReply* r = m_partySseReply;
        m_partySseReply = nullptr;
        QObject::disconnect(r, nullptr, this, nullptr);
        r->abort();
        r->deleteLater();
    }
    m_partySseBuf.clear();
}

void RealtimeSyncClient::handlePartyEvent(const QVariantMap& ev) {
    const QString type = ev.value(QStringLiteral("type")).toString();
    const QString action = ev.value(QStringLiteral("action")).toString();
    const QString senderId = ev.value(QStringLiteral("sender_client_id")).toString();
    const QVariantMap room = ev.value(QStringLiteral("room")).toMap();

    auto processChatList = [this](const QVariantList& chatList) {
        bool unreadChanged = false;
        if (m_seenChatIds.size() > 500) {
            m_seenChatIds.clear();
            seedSeenChatIds(m_partyChat);
        }
        for (const QVariant& cv : chatList) {
            const QVariantMap m = cv.toMap();
            QString msgId = m.value(QStringLiteral("id")).toString();
            if (msgId.isEmpty()) {
                msgId = m.value(QStringLiteral("client_id")).toString() + QLatin1Char('|') +
                        m.value(QStringLiteral("created_at")).toString() + QLatin1Char('|') +
                        m.value(QStringLiteral("message")).toString();
            }
            if (msgId.isEmpty() || m_seenChatIds.contains(msgId)) {
                continue;
            }
            m_seenChatIds.insert(msgId);
            const QString msgClientId = m.value(QStringLiteral("client_id")).toString();
            const QString msgText = m.value(QStringLiteral("message")).toString();
            if (!msgText.trimmed().isEmpty() && msgClientId != m_clientId) {
                if (!m_partyChatOpen) {
                    ++m_partyUnreadCount;
                    unreadChanged = true;
                }
                if (!m_partyChatMuted) {
                    QString sName = m.value(QStringLiteral("sender_name")).toString().trimmed();
                    if (sName.isEmpty()) sName = QStringLiteral("Guest");
                    emit partyFloatingChatBubble(sName, msgText, msgId);
                }
            }
        }
        m_partyChat = chatList;
        emit partyStateChanged();
        emit partyChatChanged();
        if (unreadChanged) {
            emit partyUnreadChanged();
        }
    };

    if (!room.isEmpty()) {
        const qint64 roomSeq = room.value(QStringLiteral("seq")).toLongLong();
        if (roomSeq > 0 && m_lastPartySeq > 0 && roomSeq < m_lastPartySeq) {
            return;
        }
        if (roomSeq > m_lastPartySeq) {
            m_lastPartySeq = roomSeq;
        }

        m_partyRoom = room;
        m_partyMembers = qMax(1, room.value(QStringLiteral("member_count"), 1).toInt());
        QVariantList chatList = room.value(QStringLiteral("chat")).toList();

        if (chatList.isEmpty() &&
            (type == QStringLiteral("chat") || type == QStringLiteral("react")) &&
            !ev.value(QStringLiteral("message")).toString().trimmed().isEmpty()) {
            QVariantMap synth;
            synth.insert(QStringLiteral("id"), ev.value(QStringLiteral("id")).toString());
            synth.insert(QStringLiteral("client_id"), senderId);
            synth.insert(QStringLiteral("sender_name"), ev.value(QStringLiteral("sender_name")).toString());
            synth.insert(QStringLiteral("action"), type);
            synth.insert(QStringLiteral("message"), ev.value(QStringLiteral("message")).toString());
            chatList = m_partyChat;
            chatList.append(synth);
        }

        processChatList(chatList);
    } else if ((type == QStringLiteral("chat") || type == QStringLiteral("react")) &&
               !ev.value(QStringLiteral("message")).toString().trimmed().isEmpty()) {
        QVariantMap synth;
        synth.insert(QStringLiteral("id"), ev.value(QStringLiteral("id")).toString());
        synth.insert(QStringLiteral("client_id"), senderId);
        synth.insert(QStringLiteral("sender_name"), ev.value(QStringLiteral("sender_name")).toString());
        synth.insert(QStringLiteral("action"), type);
        synth.insert(QStringLiteral("message"), ev.value(QStringLiteral("message")).toString());
        QVariantList chatList = m_partyChat;
        chatList.append(synth);
        processChatList(chatList);
    }

    if (room.isEmpty() || senderId == m_clientId) {
        return;
    }

    if (type == QStringLiteral("media")) {
        m_remoteApplyGuard.restart();
        emit partyLaunchMediaRequested(room);
        return;
    }

    const bool isHostInitJoin = (action == QStringLiteral("join") && senderId.isEmpty() && isPartyHost());
    if ((type == QStringLiteral("state") || type == QStringLiteral("sync")) &&
        action != QStringLiteral("set_guest_control") &&
        !isHostInitJoin) {
        m_remoteApplyGuard.restart();
        emit partyRemoteSync(
            room.value(QStringLiteral("position_ms")).toLongLong(),
            room.value(QStringLiteral("playing")).toBool(),
            room.value(QStringLiteral("speed"), 1.0).toDouble());
        emit partyRemoteSyncEvent(ev);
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
    }, this);
    connectHandoffSse();
}

void RealtimeSyncClient::stopHandoffMonitor() {
    m_handoffMonitorActive = false;
    m_handoffReconnectTimer.stop();
    m_handoffWatchdogTimer.stop();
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
    m_handoffWatchdogTimer.start(kSseWatchdogMs);

    connect(reply, &QNetworkReply::readyRead, this, [this, reply]() {
        if (!reply->isOpen() || !reply->isReadable()) return;
        const QByteArray chunk = reply->readAll();
        if (chunk.isEmpty()) return;
        m_handoffWatchdogTimer.start(kSseWatchdogMs);

        const int status = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
        if (status >= 400) {
            return;
        }

        m_handoffSseBuf.append(chunk);
        if (m_handoffSseBuf.size() > kMaxSseBufBytes) {
            qWarning("[Sync] Handoff SSE buffer exceeded 1 MiB; reconnecting");
            disconnectHandoffSse();
            if (m_handoffMonitorActive) {
                m_handoffReconnectTimer.start(m_handoffRetryMs);
                m_handoffRetryMs = qMin(15000, m_handoffRetryMs * 2);
            }
            return;
        }

        const bool hadCommentFrame = (status == 200) && bufferHasCompleteSseComment(m_handoffSseBuf);
        const QList<QByteArray> payloads = extractSsePayloads(&m_handoffSseBuf);
        bool parsedValidEvent = false;
        for (const QByteArray& raw : payloads) {
            const QJsonDocument doc = QJsonDocument::fromJson(raw);
            if (doc.isObject()) {
                parsedValidEvent = true;
                handleHandoffEvent(doc.object().toVariantMap());
            }
        }
        if (status == 200 && (parsedValidEvent || hadCommentFrame)) {
            m_handoffRetryMs = 1500;
        }
    });

    connect(reply, &QNetworkReply::finished, this, [this, reply]() {
        const bool isCurrent = (m_handoffSseReply == reply);
        if (isCurrent) {
            m_handoffSseReply = nullptr;
            m_handoffWatchdogTimer.stop();
        }
        const int status = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
        const QNetworkReply::NetworkError netErr = reply->error();
        reply->deleteLater();
        if (!isCurrent || !m_handoffMonitorActive) return;
        if (status == 401 || status == 403 || status == 404 ||
            netErr == QNetworkReply::AuthenticationRequiredError ||
            netErr == QNetworkReply::ContentAccessDenied ||
            netErr == QNetworkReply::ContentNotFoundError) {
            qWarning("[Sync] Handoff SSE stopped on HTTP %d", status);
            m_handoffMonitorActive = false;
            return;
        }
        m_handoffReconnectTimer.start(m_handoffRetryMs);
        m_handoffRetryMs = qMin(15000, m_handoffRetryMs * 2);
    });
}

void RealtimeSyncClient::disconnectHandoffSse() {
    m_handoffWatchdogTimer.stop();
    if (m_handoffSseReply) {
        QNetworkReply* r = m_handoffSseReply;
        m_handoffSseReply = nullptr;
        QObject::disconnect(r, nullptr, this, nullptr);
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
    }, this);
}

void RealtimeSyncClient::dismissHandoff() {
    if (!m_pendingHandoff.isEmpty()) {
        m_dismissedHandoffId = m_pendingHandoff.value(QStringLiteral("id")).toString();
    }
    m_pendingHandoff.clear();
    emit handoffStateChanged();
    if (m_api) m_api->requestMusicJson("DELETE", QStringLiteral("/api/app/handoff"), QJsonValue(), nullptr, nullptr, this);
}

void RealtimeSyncClient::consumeHandoff() {
    if (!m_pendingHandoff.isEmpty()) {
        m_dismissedHandoffId = m_pendingHandoff.value(QStringLiteral("id")).toString();
    }
    m_pendingHandoff.clear();
    emit handoffStateChanged();
    if (m_api) m_api->requestMusicJson("DELETE", QStringLiteral("/api/app/handoff"), QJsonValue(), nullptr, nullptr, this);
}
