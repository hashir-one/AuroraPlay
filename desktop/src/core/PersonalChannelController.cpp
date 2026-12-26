#include "core/PersonalChannelController.hpp"

#include "core/AppConfigStore.hpp"
#include "core/AuroraApiClient.hpp"
#include "core/DpapiVault.hpp"
#include "core/DriveController.hpp"

#include <QClipboard>
#include <QCoreApplication>
#include <QDateTime>
#include <QDir>
#include <QFile>
#include <QGuiApplication>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QNetworkReply>
#include <QNetworkRequest>
#include <QRandomGenerator>
#include <QSaveFile>
#include <QUrl>
#include <memory>

namespace {

// Build-time slots left empty for Phase 1; users supply their own keys in Settings/Wizard
// (or CI may inject AURORA_DESKTOP_API_ID / AURORA_DESKTOP_API_HASH later).
#ifndef AURORA_DESKTOP_API_ID
#define AURORA_DESKTOP_API_ID 0
#endif
#ifndef AURORA_DESKTOP_API_HASH
#define AURORA_DESKTOP_API_HASH ""
#endif

QString randomHex32() {
    QByteArray raw(32, '\0');
    for (int i = 0; i < raw.size(); ++i) {
        raw[i] = static_cast<char>(QRandomGenerator::system()->generate() & 0xFFu);
    }
    return QString::fromLatin1(raw.toHex());
}

} // namespace

PersonalChannelController::PersonalChannelController(AppConfigStore* config,
                                                     AuroraApiClient* api,
                                                     QObject* parent)
    : QObject(parent),
      m_config(config),
      m_api(api),
      m_sidecarToken(randomHex32()) {
    m_pinTimer.setSingleShot(true);
    m_pinTimer.setInterval(15000);
    connect(&m_pinTimer, &QTimer::timeout, this, &PersonalChannelController::pushPinnedIndexToSidecar);

    m_healthTimer.setInterval(15000);
    connect(&m_healthTimer, &QTimer::timeout, this, &PersonalChannelController::pollSidecarHealth);

    m_autoPollTimer.setInterval(1200);
    connect(&m_autoPollTimer, &QTimer::timeout, this, &PersonalChannelController::pollAutoSetupStatus);

    m_botQueueTimer.setInterval(1000);
    connect(&m_botQueueTimer, &QTimer::timeout, this, &PersonalChannelController::onBotQueueTick);

    if (m_config) {
        m_channelId = m_config->personalChannelId();
        m_channelTitle = m_config->personalChannelTitle();
        m_linked = (m_channelId > 0);
        DpapiVault::Secrets sec;
        if (DpapiVault::loadSecrets(m_config->configDir(), &sec)) {
            m_botCount = sec.botTokens.size();
            m_hasApiHashOverride = !sec.apiHash.isEmpty();
            m_hasSavedUserSession = !sec.userSessionB64.isEmpty();
        }
        m_pendingBotsRemaining = m_config->personalPendingBotsRemaining();
        m_pendingBotsTarget = m_config->personalPendingBotsTarget();
        m_pendingBotsNextAt = m_config->personalPendingBotsNextAt();
        m_pendingBotsReason = m_config->personalPendingBotsReason();
        if (m_pendingBotsRemaining > 0) {
            m_pendingBotsNeedsAuth = !m_hasSavedUserSession;
            m_botQueueTimer.start();
        }
        loadLibraryIndex();
    }
}

PersonalChannelController::~PersonalChannelController() {
    stopSidecar();
}

QString PersonalChannelController::routingMode() const {
    return m_config ? m_config->personalRoutingMode() : QStringLiteral("auto");
}

void PersonalChannelController::setRoutingMode(const QString& mode) {
    if (!m_config) return;
    m_config->setPersonalRoutingMode(mode);
    emit stateChanged();
    if (routingMode() == QStringLiteral("server")) {
        stopSidecar();
    } else if (m_linked && m_botCount > 0) {
        ensureSidecarStarted();
    }
}

int PersonalChannelController::apiIdOverride() const {
    return m_config ? m_config->personalApiIdOverride() : 0;
}

bool PersonalChannelController::canRoutePersonal() const {
    return m_linked && m_botCount > 0 && routingMode() != QStringLiteral("server");
}

QString PersonalChannelController::libraryIndexPath() const {
    return m_config ? QDir(m_config->configDir()).filePath(QStringLiteral("personal_library_index.json")) : QString();
}

QString PersonalChannelController::sidecarExecutablePath() {
    const QString appDir = QCoreApplication::applicationDirPath();
    const QString beside = QDir(appDir).filePath(QStringLiteral("personal-proxy.exe"));
    if (QFile::exists(beside)) return beside;
    const QString devBuild = QDir(appDir).filePath(QStringLiteral("../personal-proxy.exe"));
    if (QFile::exists(devBuild)) return QDir::cleanPath(devBuild);
    return beside;
}

QString PersonalChannelController::parseSidecarReadyLine(const QByteArray& line, int* portOut) {
    const QJsonDocument doc = QJsonDocument::fromJson(line.trimmed());
    if (!doc.isObject()) return QStringLiteral("Invalid sidecar readiness line");
    const QJsonObject obj = doc.object();
    const int port = obj.value(QStringLiteral("port")).toInt(0);
    if (port <= 0 || port > 65535) return QStringLiteral("Sidecar reported invalid port");
    if (portOut) *portOut = port;
    return {};
}

QString PersonalChannelController::formatCooldownSeconds(int totalSec) {
    const int s = qMax(0, totalSec);
    const int h = s / 3600;
    const int m = (s % 3600) / 60;
    const int sec = s % 60;
    if (h > 0) {
        return QStringLiteral("%1h %2m %3s")
            .arg(h)
            .arg(m, 2, 10, QLatin1Char('0'))
            .arg(sec, 2, 10, QLatin1Char('0'));
    }
    return QStringLiteral("%1:%2")
        .arg(m, 2, 10, QLatin1Char('0'))
        .arg(sec, 2, 10, QLatin1Char('0'));
}

int PersonalChannelController::pendingBotsCountdownSec() const {
    if (m_pendingBotsRemaining <= 0 || m_pendingBotsNextAt <= 0) return 0;
    const qint64 now = QDateTime::currentSecsSinceEpoch();
    return static_cast<int>(qMax<qint64>(0, m_pendingBotsNextAt - now));
}

QString PersonalChannelController::buildLocalStreamUrl(int userMsgId) const {
    if (m_sidecarPort <= 0 || userMsgId <= 0) return {};
    return QStringLiteral("http://127.0.0.1:%1/stream/%2?tok=%3")
        .arg(m_sidecarPort)
        .arg(userMsgId)
        .arg(m_sidecarToken);
}

QString PersonalChannelController::cachedPersonalStreamUrl(qint64 sourceChannelId, int sourceMsgId) const {
    if (!m_sidecarReady || m_sidecarPort <= 0 || sourceMsgId <= 0) return {};
    for (const QVariant& v : m_cachedLibrary) {
        const QVariantMap m = v.toMap();
        if (m.value(QStringLiteral("source_channel_id")).toLongLong() == sourceChannelId &&
            m.value(QStringLiteral("source_msg_id")).toInt() == sourceMsgId) {
            const int uMsg = m.value(QStringLiteral("user_msg_id")).toInt();
            if (uMsg > 0) return buildLocalStreamUrl(uMsg);
        }
    }
    return {};
}

void PersonalChannelController::ensureSidecarStarted() {
    if (sidecarRunning()) {
        if (m_sidecarPort > 0 && !m_sidecarConfigured && m_linked && m_botCount > 0) {
            configureSidecarFromVault();
        }
        return;
    }
    // Attach to an existing persistent Drive daemon (daemon.json) instead of spawning a duplicate sidecar.
    if (m_config) {
        const QString lockPath = QDir(DriveController::driveDataDirForConfig(m_config->configDir())).filePath(QStringLiteral("daemon.json"));
        QFile lf(lockPath);
        if (lf.open(QIODevice::ReadOnly)) {
            int dPort = 0;
            QString dTok;
            if (DriveController::parseDaemonLockJson(lf.readAll(), &dPort, &dTok)) {
                m_sidecarPort = dPort;
                m_sidecarToken = dTok;
                m_attachedToDaemon = true;
                m_sidecarReady = true;
                requestSidecarJson("GET", QStringLiteral("/v1/control/health"), {},
                                   [this](const QJsonObject&, const QString& err) {
                    if (!err.isEmpty() && m_attachedToDaemon) {
                        // Stale daemon.json left behind — fall back cleanly to stdin-pipe sidecar.
                        m_attachedToDaemon = false;
                        m_sidecarReady = false;
                        m_sidecarConfigured = false;
                        m_sidecarPort = 0;
                        m_healthTimer.stop();
                        ensureSidecarStarted();
                    }
                });
                m_healthTimer.start();
                emit stateChanged();
                if (!m_pendingQrCode.isEmpty()) {
                    const QString qrTxt = m_pendingQrCode;
                    m_pendingQrCode.clear();
                    requestPairingQr(qrTxt);
                }
                if (m_hasPendingAutoStart && m_autoGotVerifyCode) {
                    sendPendingAutoStart();
                }
                if (m_linked && m_botCount > 0) {
                    configureSidecarFromVault();
                }
                return;
            }
        }
    }
    const QString exe = sidecarExecutablePath();
    if (!QFile::exists(exe)) {
        m_lastError = QStringLiteral("personal-proxy.exe not found beside AuroraPlay.exe");
        emit stateChanged();
        return;
    }
    m_stdoutBuf.clear();
    m_sidecarPort = 0;
    m_sidecarReady = false;
    m_sidecarConfigured = false;
    if (m_sidecarToken.isEmpty()) m_sidecarToken = randomHex32();

    auto* proc = new QProcess(this);
    m_sidecar = proc;
    proc->setProcessChannelMode(QProcess::SeparateChannels);

    connect(proc, &QProcess::readyReadStandardOutput, this, [this, proc]() {
        m_stdoutBuf.append(proc->readAllStandardOutput());
        const int nl = m_stdoutBuf.indexOf('\n');
        if (nl >= 0 && m_sidecarPort <= 0) {
            const QByteArray line = m_stdoutBuf.left(nl);
            int port = 0;
            const QString err = parseSidecarReadyLine(line, &port);
            if (err.isEmpty()) {
                m_sidecarPort = port;
                m_lastError.clear();
                emit stateChanged();
                if (!m_pendingQrCode.isEmpty()) {
                    const QString qrTxt = m_pendingQrCode;
                    m_pendingQrCode.clear();
                    requestPairingQr(qrTxt);
                }
                if (m_hasPendingAutoStart && m_autoGotVerifyCode) {
                    sendPendingAutoStart();
                }
                if (m_linked && m_botCount > 0) {
                    configureSidecarFromVault();
                } else {
                    m_sidecarReady = true;
                    emit stateChanged();
                }
                m_healthTimer.start();
            } else {
                m_lastError = err;
                emit stateChanged();
            }
        }
    });

    connect(proc, QOverload<int, QProcess::ExitStatus>::of(&QProcess::finished), this,
            [this](int, QProcess::ExitStatus) {
        m_healthTimer.stop();
        m_sidecarReady = false;
        m_sidecarConfigured = false;
        m_sidecarPort = 0;
        emit stateChanged();
    });

    proc->start(exe, QStringList());
    if (!proc->waitForStarted(3000)) {
        m_lastError = QStringLiteral("Failed to launch personal-proxy.exe");
        emit stateChanged();
        return;
    }

    // Pass per-launch secret token over stdin pipe (never CLI args!)
    QJsonObject hs;
    hs.insert(QStringLiteral("token"), m_sidecarToken);
    hs.insert(QStringLiteral("parent_pid"), static_cast<qint64>(QCoreApplication::applicationPid()));
    hs.insert(QStringLiteral("session_dir"),
              m_config ? QDir(m_config->configDir()).filePath(QStringLiteral("personal_sessions")) : QString());
    proc->write(QJsonDocument(hs).toJson(QJsonDocument::Compact) + '\n');
}

void PersonalChannelController::stopSidecar() {
    m_healthTimer.stop();
    m_pinTimer.stop();
    m_autoPollTimer.stop();
    if (m_attachedToDaemon) {
        // Never kill the persistent Drive daemon or unmount Z:\ when AuroraPlay.exe exits!
        m_attachedToDaemon = false;
        m_sidecarReady = false;
        m_sidecarConfigured = false;
        m_sidecarPort = 0;
        emit stateChanged();
        return;
    }
    if (m_sidecar) {
        QProcess* p = m_sidecar.data();
        m_sidecar.clear();
        p->closeWriteChannel();
        if (!p->waitForFinished(1200)) {
            p->kill();
            p->waitForFinished(800);
        }
        p->deleteLater();
    }
    m_sidecarReady = false;
    m_sidecarConfigured = false;
    m_sidecarPort = 0;
    emit stateChanged();
}

void PersonalChannelController::requestSidecarJson(const QByteArray& method, const QString& path,
                                                   const QJsonObject& body,
                                                   std::function<void(const QJsonObject&, const QString&)> cb) {
    if (m_sidecarPort <= 0) {
        if (cb) cb({}, QStringLiteral("Sidecar not started yet"));
        return;
    }
    QNetworkRequest req(QUrl(QStringLiteral("http://127.0.0.1:%1%2").arg(m_sidecarPort).arg(path)));
    req.setRawHeader("X-Sidecar-Token", m_sidecarToken.toUtf8());
    req.setHeader(QNetworkRequest::ContentTypeHeader, QStringLiteral("application/json"));
    req.setTransferTimeout(25000);

    QNetworkReply* reply = (method == "GET")
                               ? m_nam.get(req)
                               : m_nam.post(req, QJsonDocument(body).toJson(QJsonDocument::Compact));
    connect(reply, &QNetworkReply::finished, this, [reply, cb]() {
        const QByteArray raw = reply->readAll();
        const QJsonDocument doc = QJsonDocument::fromJson(raw);
        const QJsonObject obj = doc.isObject() ? doc.object() : QJsonObject();
        if (reply->error() != QNetworkReply::NoError && obj.isEmpty()) {
            if (cb) cb({}, reply->errorString());
        } else if (obj.contains(QStringLiteral("ok")) && !obj.value(QStringLiteral("ok")).toBool()) {
            if (cb) cb(obj, obj.value(QStringLiteral("error")).toString(QStringLiteral("Sidecar request failed")));
        } else {
            if (cb) cb(obj, QString());
        }
        reply->deleteLater();
    });
}

void PersonalChannelController::configureSidecarFromVault() {
    if (!m_config || m_configurePending || m_sidecarPort <= 0 || m_channelId <= 0) return;
    DpapiVault::Secrets sec;
    QString vErr;
    if (!DpapiVault::loadSecrets(m_config->configDir(), &sec, &vErr)) {
        m_lastError = vErr;
        emit stateChanged();
        return;
    }
    const int apiId = sec.apiId > 0 ? sec.apiId : (m_config->personalApiIdOverride() > 0 ? m_config->personalApiIdOverride() : AURORA_DESKTOP_API_ID);
    const QString apiHash = !sec.apiHash.isEmpty() ? sec.apiHash : QStringLiteral(AURORA_DESKTOP_API_HASH);
    if (apiId <= 0 || apiHash.isEmpty() || sec.botTokens.isEmpty()) {
        m_lastError = QStringLiteral("Add your Telegram api_id/api_hash and at least one bot token to activate personal streaming.");
        emit stateChanged();
        return;
    }

    m_configurePending = true;
    QJsonObject body;
    body.insert(QStringLiteral("api_id"), apiId);
    body.insert(QStringLiteral("api_hash"), apiHash);
    body.insert(QStringLiteral("channel_id"), m_channelId);
    body.insert(QStringLiteral("bot_tokens"), QJsonArray::fromStringList(sec.botTokens));

    requestSidecarJson("POST", QStringLiteral("/v1/control/configure"), body,
                       [this](const QJsonObject& obj, const QString& err) {
        m_configurePending = false;
        if (!err.isEmpty()) {
            m_sidecarReady = false;
            m_sidecarConfigured = false;
            m_lastError = err;
            emit stateChanged();
            return;
        }
        m_sidecarConfigured = true;
        m_sidecarReady = obj.value(QStringLiteral("ready")).toBool(true);
        m_botStatuses = obj.value(QStringLiteral("bots")).toArray().toVariantList();
        m_lastError.clear();
        emit stateChanged();
    });
}

void PersonalChannelController::pollSidecarHealth() {
    if (m_sidecarPort <= 0 || !sidecarRunning()) return;
    requestSidecarJson("GET", QStringLiteral("/v1/control/health"), {},
                       [this](const QJsonObject& obj, const QString& err) {
        if (!err.isEmpty()) return;
        m_sidecarReady = obj.value(QStringLiteral("ready")).toBool(false);
        m_botStatuses = obj.value(QStringLiteral("bots")).toArray().toVariantList();
        emit stateChanged();
    });
}

void PersonalChannelController::refreshStatus() {
    if (!m_api || !m_config || m_config->authToken().isEmpty()) return;
    m_api->requestMusicJson("GET", QStringLiteral("/api/personal/status"), QJsonValue(), nullptr,
                            [this](const QVariant& data, const QString& err) {
        if (!err.isEmpty()) return;
        const QVariantMap m = data.toMap();
        m_linked = m.value(QStringLiteral("linked"), false).toBool();
        m_channelId = m.value(QStringLiteral("channel_id"), 0).toLongLong();
        m_channelTitle = m.value(QStringLiteral("channel_title")).toString();
        m_bridgeBotUsername = m.value(QStringLiteral("bridge_bot_username")).toString();
        m_syncEnabled = m.value(QStringLiteral("sync_enabled"), true).toBool();
        m_adminQuarantined = m.value(QStringLiteral("sync_disabled_by_admin"), false).toBool();
        m_quarantineReason = m.value(QStringLiteral("quarantine_reason")).toString();
        m_quotaHourUsed = m.value(QStringLiteral("quota_hour_used"), 0).toInt();
        m_quotaHourLimit = m.value(QStringLiteral("quota_hour_limit"), 30).toInt();
        m_quotaDayUsed = m.value(QStringLiteral("quota_day_used"), 0).toInt();
        m_quotaDayLimit = m.value(QStringLiteral("quota_day_limit"), 150).toInt();
        if (const QString cn = m.value(QStringLiteral("consent_notice")).toString(); !cn.isEmpty()) {
            m_consentNotice = cn;
            emit wizardChanged();
        }
        if (m_config) {
            m_config->setPersonalChannelId(m_linked ? m_channelId : 0);
            m_config->setPersonalChannelTitle(m_linked ? m_channelTitle : QString());
            if (int pin = m.value(QStringLiteral("pinned_index_msg_id"), 0).toInt(); pin > 0) {
                m_config->setPersonalPinnedMsgId(pin);
            }
        }
        emit stateChanged();
        if (m_linked && m_botCount > 0 && routingMode() != QStringLiteral("server")) {
            ensureSidecarStarted();
        }
    }, this);
}

void PersonalChannelController::saveApiKeys(int apiId, const QString& apiHash) {
    if (!m_config) return;
    DpapiVault::Secrets sec;
    DpapiVault::loadSecrets(m_config->configDir(), &sec);
    sec.apiId = apiId > 0 ? apiId : 0;
    sec.apiHash = apiHash.trimmed();
    QString err;
    if (!DpapiVault::saveSecrets(m_config->configDir(), sec, &err)) {
        m_lastError = err;
        emit toastRequested(err);
        emit stateChanged();
        return;
    }
    m_config->setPersonalApiIdOverride(sec.apiId);
    m_hasApiHashOverride = !sec.apiHash.isEmpty();
    m_lastError.clear();
    emit toastRequested(QStringLiteral("Saved Telegram API keys securely (DPAPI)"));
    emit stateChanged();
    if (m_linked && m_botCount > 0) {
        ensureSidecarStarted();
    }
}

void PersonalChannelController::startLink(const QString& optionalChannelRef) {
    if (!m_api) return;
    m_busy = true;
    m_lastError.clear();
    emit stateChanged();

    QJsonObject body;
    if (!optionalChannelRef.trimmed().isEmpty()) {
        body.insert(QStringLiteral("channel_ref"), optionalChannelRef.trimmed());
    }
    m_api->requestMusicJson("POST", QStringLiteral("/api/personal/link/start"), body, nullptr,
                            [this](const QVariant& data, const QString& err) {
        m_busy = false;
        if (!err.isEmpty()) {
            m_lastError = err;
            emit toastRequested(err);
            emit stateChanged();
            return;
        }
        const QVariantMap m = data.toMap();
        m_pendingVerifyCode = m.value(QStringLiteral("verify_code")).toString();
        if (const QString bu = m.value(QStringLiteral("bridge_bot_username")).toString(); !bu.isEmpty()) {
            m_bridgeBotUsername = bu;
        }
        if (const QString cn = m.value(QStringLiteral("consent_notice")).toString(); !cn.isEmpty()) {
            m_consentNotice = cn;
        }
        emit wizardChanged();
        emit stateChanged();
    }, this);
}

void PersonalChannelController::verifyLink(const QString& verifyCode, const QString& optionalChannelRef, bool consentAccepted) {
    if (!m_api) return;
    m_busy = true;
    m_lastError.clear();
    emit stateChanged();

    QJsonObject body;
    body.insert(QStringLiteral("verify_code"), verifyCode.trimmed().toUpper());
    body.insert(QStringLiteral("channel_ref"), optionalChannelRef.trimmed());
    body.insert(QStringLiteral("consent_accepted"), consentAccepted);

    m_api->requestMusicJson("POST", QStringLiteral("/api/personal/link/verify"), body, nullptr,
                            [this](const QVariant& data, const QString& err) {
        m_busy = false;
        if (!err.isEmpty()) {
            m_lastError = err;
            emit toastRequested(err);
            emit stateChanged();
            return;
        }
        const QVariantMap m = data.toMap();
        if (m.value(QStringLiteral("pending"), false).toBool()) {
            m_lastError = m.value(QStringLiteral("error")).toString();
            emit stateChanged();
            return;
        }
        m_linked = m.value(QStringLiteral("linked"), false).toBool();
        m_channelId = m.value(QStringLiteral("channel_id"), 0).toLongLong();
        m_channelTitle = m.value(QStringLiteral("channel_title")).toString();
        if (m_config) {
            m_config->setPersonalChannelId(m_channelId);
            m_config->setPersonalChannelTitle(m_channelTitle);
        }
        emit stateChanged();
        if (m_linked) {
            emit toastRequested(QStringLiteral("Linked channel \"%1\"!").arg(m_channelTitle));
            emit linkVerified(m_channelId, m_channelTitle);
            ensureSidecarStarted();
        }
    }, this);
}

void PersonalChannelController::testBotTokens(const QStringList& tokens, qint64 channelIdOverride) {
    if (!m_config) return;
    ensureSidecarStarted();
    if (m_sidecarPort <= 0) {
        m_lastError = QStringLiteral("Starting local Telegram sidecar — please try again in 1 second.");
        emit stateChanged();
        return;
    }
    DpapiVault::Secrets sec;
    DpapiVault::loadSecrets(m_config->configDir(), &sec);
    const int apiId = sec.apiId > 0 ? sec.apiId : (m_config->personalApiIdOverride() > 0 ? m_config->personalApiIdOverride() : AURORA_DESKTOP_API_ID);
    const QString apiHash = !sec.apiHash.isEmpty() ? sec.apiHash : QStringLiteral(AURORA_DESKTOP_API_HASH);
    if (apiId <= 0 || apiHash.isEmpty()) {
        m_lastError = QStringLiteral("Enter your Telegram api_id and api_hash first.");
        emit stateChanged();
        return;
    }

    m_busy = true;
    emit stateChanged();
    QJsonObject body;
    body.insert(QStringLiteral("api_id"), apiId);
    body.insert(QStringLiteral("api_hash"), apiHash);
    body.insert(QStringLiteral("channel_id"), channelIdOverride > 0 ? channelIdOverride : m_channelId);
    body.insert(QStringLiteral("bot_tokens"), QJsonArray::fromStringList(tokens));

    requestSidecarJson("POST", QStringLiteral("/v1/control/verify-channel"), body,
                       [this](const QJsonObject& obj, const QString& err) {
        m_busy = false;
        m_verifyResults = obj.value(QStringLiteral("results")).toArray().toVariantList();
        if (!err.isEmpty()) m_lastError = err;
        else m_lastError.clear();
        emit wizardChanged();
        emit stateChanged();
    });
}

void PersonalChannelController::saveTokensAndStart(const QStringList& tokens) {
    if (!m_config) return;
    QStringList clean;
    for (const QString& t : tokens) {
        const QString c = t.trimmed();
        if (!c.isEmpty() && !clean.contains(c)) clean.append(c);
    }
    if (clean.isEmpty()) {
        m_lastError = QStringLiteral("Paste at least one Telegram bot token from @BotFather");
        emit stateChanged();
        return;
    }
    DpapiVault::Secrets sec;
    DpapiVault::loadSecrets(m_config->configDir(), &sec);
    sec.botTokens = clean;
    QString err;
    if (!DpapiVault::saveSecrets(m_config->configDir(), sec, &err)) {
        m_lastError = err;
        emit toastRequested(err);
        emit stateChanged();
        return;
    }
    m_botCount = clean.size();
    m_sidecarConfigured = false;
    emit toastRequested(QStringLiteral("Saved %1 bot token%2 (encrypted with Windows DPAPI)").arg(m_botCount).arg(m_botCount == 1 ? "" : "s"));
    emit stateChanged();
    if (m_linked) {
        ensureSidecarStarted();
        schedulePinnedIndexPush();
    }
}

void PersonalChannelController::mergeTokensAndStart(const QStringList& tokens) {
    if (!m_config) return;
    DpapiVault::Secrets sec;
    DpapiVault::loadSecrets(m_config->configDir(), &sec);
    int added = 0;
    for (const QString& t : tokens) {
        const QString c = t.trimmed();
        if (!c.isEmpty() && !sec.botTokens.contains(c)) {
            sec.botTokens.append(c);
            ++added;
        }
    }
    if (sec.botTokens.isEmpty()) {
        m_lastError = QStringLiteral("Paste at least one Telegram bot token from @BotFather");
        emit stateChanged();
        return;
    }
    QString err;
    if (!DpapiVault::saveSecrets(m_config->configDir(), sec, &err)) {
        m_lastError = err;
        emit toastRequested(err);
        emit stateChanged();
        return;
    }
    m_botCount = sec.botTokens.size();
    m_sidecarConfigured = false;
    emit toastRequested(added > 0
                            ? QStringLiteral("Added %1 bot token(s) — %2 total in DPAPI vault").arg(added).arg(m_botCount)
                            : QStringLiteral("Kept %1 existing bot token(s) in DPAPI vault").arg(m_botCount));
    emit stateChanged();
    if (m_linked) {
        ensureSidecarStarted();
        schedulePinnedIndexPush();
    }
}

void PersonalChannelController::unlinkChannel() {
    if (m_api) {
        m_api->requestMusicJson("DELETE", QStringLiteral("/api/personal/link"), QJsonValue(), nullptr,
                                [this](const QVariant&, const QString& err) {
            if (!err.isEmpty()) emit toastRequested(err);
        }, this);
    }
    clearPendingBotsInternal(true);
    m_linked = false;
    m_channelId = 0;
    m_channelTitle.clear();
    m_botCount = 0;
    m_hasSavedUserSession = false;
    m_botStatuses.clear();
    m_pendingVerifyCode.clear();
    if (m_config) {
        DpapiVault::clearSecrets(m_config->configDir());
        m_config->setPersonalChannelId(0);
        m_config->setPersonalChannelTitle(QString());
        m_config->setPersonalPinnedMsgId(0);
    }
    stopSidecar();
    emit toastRequested(QStringLiteral("Personal channel unlinked and local vault cleared"));
    emit stateChanged();
}

void PersonalChannelController::ensureMediaForPlayback(qint64 titleId, qint64 sourceChannelId, int sourceMsgId,
                                                       const QString& titleHint, const QString& posterUrl,
                                                       bool isPrefetch, int deadlineMs, EnsureMediaCallback cb) {
    if (!canRoutePersonal() || sourceMsgId <= 0 || !m_api) {
        if (cb) cb(QString());
        return;
    }
    if (isPrefetch) {
        const QString pKey = QStringLiteral("%1:%2:%3").arg(titleId).arg(sourceChannelId).arg(sourceMsgId);
        if (m_lastActivePrefetchKey == pKey) {
            if (cb) cb(QString());
            return;
        }
        m_lastActivePrefetchKey = pKey;
    }

    ensureSidecarStarted();
    const QString cached = cachedPersonalStreamUrl(sourceChannelId, sourceMsgId);
    if (!cached.isEmpty()) {
        if (cb) cb(cached);
        return;
    }

    auto answered = std::make_shared<bool>(false);
    auto* deadlineTimer = (deadlineMs > 0 && cb) ? new QTimer(this) : nullptr;
    if (deadlineTimer) {
        deadlineTimer->setSingleShot(true);
        connect(deadlineTimer, &QTimer::timeout, this, [answered, cb, deadlineTimer]() {
            if (!*answered) {
                *answered = true;
                cb(QString()); // Seamless fallback to Server while Bridge Bot forward finishes in background!
            }
            deadlineTimer->deleteLater();
        });
        deadlineTimer->start(deadlineMs);
    }

    QJsonObject body;
    body.insert(QStringLiteral("title_id"), titleId);
    body.insert(QStringLiteral("source_channel_id"), sourceChannelId);
    body.insert(QStringLiteral("source_msg_id"), sourceMsgId);
    body.insert(QStringLiteral("is_prefetch"), isPrefetch);

    m_api->requestMusicJson("POST", QStringLiteral("/api/personal/ensure-media"), body, nullptr,
                            [this, answered, cb, deadlineTimer, titleId, sourceChannelId, sourceMsgId, titleHint, posterUrl](const QVariant& data, const QString& err) {
        if (deadlineTimer) {
            deadlineTimer->stop();
            deadlineTimer->deleteLater();
        }
        if (!err.isEmpty()) {
            if (!*answered && cb) {
                *answered = true;
                cb(QString());
            }
            return;
        }
        const QVariantMap m = data.toMap();
        const qint64 uCh = m.value(QStringLiteral("user_channel_id")).toLongLong();
        const int uMsg = m.value(QStringLiteral("user_msg_id")).toInt();
        const QString resolvedTitle = m.value(QStringLiteral("title")).toString().isEmpty()
                                          ? titleHint
                                          : m.value(QStringLiteral("title")).toString();
        const QVariantMap pMeta = m.value(QStringLiteral("poster_meta")).toMap();
        const QString resolvedPoster = pMeta.value(QStringLiteral("poster_url")).toString().isEmpty()
                                           ? posterUrl
                                           : pMeta.value(QStringLiteral("poster_url")).toString();
        if (uCh > 0 && uMsg > 0) {
            upsertLibraryEntry(titleId, sourceChannelId, sourceMsgId, uCh, uMsg, resolvedTitle, resolvedPoster);
            if (!*answered && cb) {
                *answered = true;
                cb(buildLocalStreamUrl(uMsg));
            }
            return;
        }
        if (!*answered && cb) {
            *answered = true;
            cb(QString());
        }
    }, this);
}

void PersonalChannelController::upsertLibraryEntry(qint64 mediaId, qint64 srcChId, int srcMsgId,
                                                   qint64 userChId, int userMsgId,
                                                   const QString& title, const QString& posterUrl) {
    bool updated = false;
    for (int i = 0; i < m_cachedLibrary.size(); ++i) {
        QVariantMap row = m_cachedLibrary[i].toMap();
        if (row.value(QStringLiteral("source_channel_id")).toLongLong() == srcChId &&
            row.value(QStringLiteral("source_msg_id")).toInt() == srcMsgId) {
            row.insert(QStringLiteral("user_channel_id"), userChId);
            row.insert(QStringLiteral("user_msg_id"), userMsgId);
            if (mediaId > 0) row.insert(QStringLiteral("media_id"), mediaId);
            if (!title.isEmpty()) row.insert(QStringLiteral("title"), title);
            if (!posterUrl.isEmpty()) row.insert(QStringLiteral("poster_url"), posterUrl);
            m_cachedLibrary[i] = row;
            updated = true;
            break;
        }
    }
    if (!updated) {
        QVariantMap row;
        row.insert(QStringLiteral("media_id"), mediaId);
        row.insert(QStringLiteral("source_channel_id"), srcChId);
        row.insert(QStringLiteral("source_msg_id"), srcMsgId);
        row.insert(QStringLiteral("user_channel_id"), userChId);
        row.insert(QStringLiteral("user_msg_id"), userMsgId);
        row.insert(QStringLiteral("title"), title);
        row.insert(QStringLiteral("poster_url"), posterUrl);
        m_cachedLibrary.append(row);
    }
    saveLibraryIndex();
    schedulePinnedIndexPush();
    emit libraryChanged();
}

void PersonalChannelController::loadLibraryIndex() {
    const QString p = libraryIndexPath();
    if (p.isEmpty()) return;
    QFile f(p);
    if (!f.open(QIODevice::ReadOnly)) return;
    const QJsonDocument doc = QJsonDocument::fromJson(f.readAll());
    if (!doc.isObject()) return;
    m_cachedLibrary = doc.object().value(QStringLiteral("items")).toArray().toVariantList();
    emit libraryChanged();
}

void PersonalChannelController::saveLibraryIndex() {
    const QString p = libraryIndexPath();
    if (p.isEmpty()) return;
    QJsonObject root;
    root.insert(QStringLiteral("version"), 1);
    root.insert(QStringLiteral("channel_id"), m_channelId);
    root.insert(QStringLiteral("items"), QJsonArray::fromVariantList(m_cachedLibrary));
    QSaveFile f(p);
    if (f.open(QIODevice::WriteOnly | QIODevice::Truncate)) {
        f.write(QJsonDocument(root).toJson(QJsonDocument::Compact));
        f.commit();
    }
}

void PersonalChannelController::schedulePinnedIndexPush() {
    if (m_sidecarReady && m_sidecarConfigured && m_linked) {
        m_pinTimer.start();
    }
}

void PersonalChannelController::pushPinnedIndexToSidecar() {
    if (!m_sidecarReady || !m_sidecarConfigured || !m_config) return;
    QJsonObject idx;
    idx.insert(QStringLiteral("version"), 1);
    idx.insert(QStringLiteral("channel_id"), m_channelId);
    idx.insert(QStringLiteral("items"), QJsonArray::fromVariantList(m_cachedLibrary));

    QJsonObject body;
    body.insert(QStringLiteral("pinned_msg_id"), m_config->personalPinnedMsgId());
    body.insert(QStringLiteral("index"), idx);

    requestSidecarJson("POST", QStringLiteral("/v1/control/index"), body,
                       [this](const QJsonObject& obj, const QString& err) {
        if (!err.isEmpty()) return;
        const int pinId = obj.value(QStringLiteral("pinned_msg_id")).toInt(0);
        if (pinId > 0 && m_config) {
            m_config->setPersonalPinnedMsgId(pinId);
            if (m_api) {
                QJsonObject srvBody;
                srvBody.insert(QStringLiteral("pinned_index_msg_id"), pinId);
                m_api->requestMusicJson("POST", QStringLiteral("/api/personal/pinned-index"), srvBody, nullptr, nullptr, this);
            }
        }
    });
}

void PersonalChannelController::recoverLibraryFromPinnedIndex() {
    ensureSidecarStarted();
    if (!m_sidecarReady || m_sidecarPort <= 0) {
        emit toastRequested(QStringLiteral("Sidecar is starting — click Recover again in a moment"));
        return;
    }
    const int pin = m_config ? m_config->personalPinnedMsgId() : 0;
    const QString path = pin > 0
                             ? QStringLiteral("/v1/control/index?pinned_msg_id=%1").arg(pin)
                             : QStringLiteral("/v1/control/index");
    requestSidecarJson("GET", path, {}, [this](const QJsonObject& obj, const QString& err) {
        if (!err.isEmpty()) {
            emit toastRequested(err);
            return;
        }
        const QJsonObject idx = obj.value(QStringLiteral("index")).toObject();
        const QVariantList items = idx.value(QStringLiteral("items")).toArray().toVariantList();
        if (!items.isEmpty()) {
            m_cachedLibrary = items;
            saveLibraryIndex();
            emit libraryChanged();
        }
        emit toastRequested(QStringLiteral("Recovered %1 items from pinned channel index").arg(items.size()));
    });
}

void PersonalChannelController::generatePairingCode(const QString& passphrase) {
    if (!m_config) return;
    DpapiVault::Secrets sec;
    QString err;
    if (!DpapiVault::loadSecrets(m_config->configDir(), &sec, &err) || sec.botTokens.isEmpty()) {
        m_pairingError = QStringLiteral("No bot tokens saved locally to export.");
        emit pairingChanged();
        return;
    }
    QVariantMap payload;
    payload.insert(QStringLiteral("channel_id"), m_channelId);
    payload.insert(QStringLiteral("channel_title"), m_channelTitle);
    payload.insert(QStringLiteral("api_id"), sec.apiId);
    payload.insert(QStringLiteral("api_hash"), sec.apiHash);
    payload.insert(QStringLiteral("bot_tokens"), sec.botTokens);
    payload.insert(QStringLiteral("pinned_msg_id"), m_config->personalPinnedMsgId());

    QString code;
    if (!DpapiVault::encryptPairingBundle(payload, passphrase, &code, &err)) {
        m_pairingError = err;
        emit pairingChanged();
        return;
    }
    m_pairingError.clear();
    m_lastPairingCode = code;
    m_lastPairingQrRows.clear();
    emit pairingChanged();
    if (m_sidecarPort > 0) {
        requestPairingQr(code);
    } else {
        m_pendingQrCode = code;
        ensureSidecarStarted();
    }
}

void PersonalChannelController::requestPairingQr(const QString& code) {
    if (m_sidecarPort <= 0) return;
    QJsonObject body;
    body.insert(QStringLiteral("text"), code);
    requestSidecarJson("POST", QStringLiteral("/v1/control/qr"), body,
                       [this](const QJsonObject& obj, const QString& err) {
        if (!err.isEmpty()) return;
        QStringList rows;
        for (const QJsonValue& v : obj.value(QStringLiteral("rows")).toArray()) {
            rows.append(v.toString());
        }
        m_lastPairingQrRows = rows;
        emit pairingChanged();
    });
}

void PersonalChannelController::importPairingCode(const QString& code, const QString& passphrase) {
    if (!m_config) return;
    QVariantMap payload;
    QString err;
    if (!DpapiVault::decryptPairingBundle(code, passphrase, &payload, &err)) {
        m_pairingError = err;
        emit pairingChanged();
        emit pairingImported(false, err);
        return;
    }
    DpapiVault::Secrets sec;
    sec.apiId = payload.value(QStringLiteral("api_id"), 0).toInt();
    sec.apiHash = payload.value(QStringLiteral("api_hash")).toString().trimmed();
    sec.botTokens = payload.value(QStringLiteral("bot_tokens")).toStringList();
    if (!DpapiVault::saveSecrets(m_config->configDir(), sec, &err)) {
        m_pairingError = err;
        emit pairingChanged();
        emit pairingImported(false, err);
        return;
    }
    m_channelId = payload.value(QStringLiteral("channel_id"), 0).toLongLong();
    m_channelTitle = payload.value(QStringLiteral("channel_title")).toString();
    m_linked = (m_channelId > 0);
    m_botCount = sec.botTokens.size();
    m_hasApiHashOverride = !sec.apiHash.isEmpty();
    m_config->setPersonalChannelId(m_channelId);
    m_config->setPersonalChannelTitle(m_channelTitle);
    m_config->setPersonalApiIdOverride(sec.apiId);
    m_config->setPersonalPinnedMsgId(payload.value(QStringLiteral("pinned_msg_id"), 0).toInt());
    m_pairingError.clear();
    emit pairingChanged();
    emit stateChanged();
    emit pairingImported(true, QStringLiteral("Imported personal channel \"%1\" — recovering pinned index...").arg(m_channelTitle));
    ensureSidecarStarted();
    QTimer::singleShot(1500, this, &PersonalChannelController::recoverLibraryFromPinnedIndex);
}

void PersonalChannelController::copyPairingCode() {
    if (m_lastPairingCode.isEmpty()) return;
    if (QClipboard* cb = QGuiApplication::clipboard()) {
        cb->setText(m_lastPairingCode);
        emit toastRequested(QStringLiteral("Copied encrypted pairing code"));
    }
}

bool PersonalChannelController::autoActive() const {
    return m_autoStage != QStringLiteral("idle") &&
           m_autoStage != QStringLiteral("completed") &&
           m_autoStage != QStringLiteral("failed") &&
           m_autoStage != QStringLiteral("cancelled");
}

void PersonalChannelController::startAutoSetup(const QString& mode, int apiId, const QString& apiHash,
                                               const QString& phone, const QString& channelTitle,
                                               int botCount, bool consentAccepted, bool keepSession) {
    startAutoSetupWithOptions(mode, apiId, apiHash, phone, channelTitle, botCount, consentAccepted, keepSession, false);
}

void PersonalChannelController::startAutoSetupWithOptions(const QString& mode, int apiId, const QString& apiHash,
                                                          const QString& phone, const QString& channelTitle,
                                                          int botCount, bool consentAccepted, bool keepSession,
                                                          bool forceNew) {
    if (!m_config || !m_api) return;
    if (!consentAccepted) {
        m_autoError = QStringLiteral("Please accept the global catalog sync notice first.");
        emit autoSetupChanged();
        return;
    }

    if (apiId > 0 || !apiHash.trimmed().isEmpty()) {
        saveApiKeys(apiId, apiHash);
    }
    DpapiVault::Secrets sec;
    DpapiVault::loadSecrets(m_config->configDir(), &sec);
    const int effApiId = sec.apiId > 0 ? sec.apiId : (m_config->personalApiIdOverride() > 0 ? m_config->personalApiIdOverride() : AURORA_DESKTOP_API_ID);
    const QString effApiHash = !sec.apiHash.isEmpty() ? sec.apiHash : QStringLiteral(AURORA_DESKTOP_API_HASH);
    if (effApiId <= 0 || effApiHash.isEmpty()) {
        m_autoError = QStringLiteral("Enter your Telegram API ID and API Hash (from my.telegram.org/apps) first.");
        m_autoStage = QStringLiteral("failed");
        m_autoFallbackManual = true;
        emit autoSetupChanged();
        return;
    }
    const QString cleanMode = mode.trimmed().toLower() == QStringLiteral("phone") ? QStringLiteral("phone") : QStringLiteral("qr");
    if (cleanMode == QStringLiteral("phone") && phone.trimmed().isEmpty()) {
        m_autoError = QStringLiteral("Enter your Telegram phone number (with country code, e.g. +91...).");
        emit autoSetupChanged();
        return;
    }

    m_claimedTokens.clear();
    m_autoQrRows.clear();
    m_discoveredChannels.clear();
    m_discoveredBots.clear();
    m_autoWarnings.clear();
    m_autoError.clear();
    m_autoFallbackManual = false;
    m_autoLoggedOut = false;
    m_autoReusedChannel = false;
    m_autoNeedsServerVerify = true;
    m_autoWaitRemainingSec = 0;
    m_autoBotLimitReached = false;
    m_autoDeferredBotsRemaining = 0;
    m_autoFloodWaitSec = 0;
    m_autoFloodReason.clear();
    m_autoCreatedChannelId = 0;
    m_autoCreatedChannelTitle.clear();
    m_autoCreatedBotUsernames.clear();
    m_autoConsent = consentAccepted;
    m_pendingKeepSession = keepSession;
    m_pendingForceNew = forceNew;
    m_isQueuedBotRun = false;
    m_pendingAutoAction = QStringLiteral("full");
    m_pendingSavedSession.clear();
    m_autoStage = QStringLiteral("starting");
    m_autoMessage = forceNew
                        ? QStringLiteral("Preparing verification code & fresh Telegram setup...")
                        : QStringLiteral("Preparing local Telegram session (will scan existing channel & bots first)...");
    m_hasPendingAutoStart = true;
    m_autoGotVerifyCode = false;
    m_pendingAutoMode = cleanMode;
    m_pendingAutoApiId = effApiId;
    m_pendingAutoApiHash = effApiHash;
    m_pendingAutoPhone = phone.trimmed();
    m_pendingAutoTitle = channelTitle.trimmed().isEmpty() ? QStringLiteral("AuroraPlay Vault") : channelTitle.trimmed();
    m_pendingAutoBotCount = qBound(1, botCount, 20);
    emit autoSetupChanged();

    ensureSidecarStarted();

    // Always request a fresh 1-time AP-XXXX-XXXX code (non-destructive for an already-verified channel).
    // If the user reuses the exact linked channel, the sidecar skips posting it and skips re-verify.
    m_api->requestMusicJson("POST", QStringLiteral("/api/personal/link/start"), QJsonObject(), nullptr,
                            [this](const QVariant& data, const QString& err) {
        if (!m_hasPendingAutoStart) return;
        if (!err.isEmpty()) {
            m_hasPendingAutoStart = false;
            m_autoStage = QStringLiteral("failed");
            m_autoError = err;
            m_autoFallbackManual = true;
            emit autoSetupChanged();
            return;
        }
        const QVariantMap m = data.toMap();
        m_pendingVerifyCode = m.value(QStringLiteral("verify_code")).toString();
        if (const QString bu = m.value(QStringLiteral("bridge_bot_username")).toString(); !bu.isEmpty()) {
            m_bridgeBotUsername = bu;
        }
        if (const QString cn = m.value(QStringLiteral("consent_notice")).toString(); !cn.isEmpty()) {
            m_consentNotice = cn;
        }
        m_autoGotVerifyCode = true;
        emit wizardChanged();
        emit stateChanged();
        if (m_sidecarPort > 0) {
            sendPendingAutoStart();
        }
    }, this);
}

void PersonalChannelController::startAutoReconnectWithSavedSession(int targetBotCount, bool consentAccepted) {
    if (!m_config || !m_api) return;
    if (!consentAccepted) {
        m_autoError = QStringLiteral("Please accept the global catalog sync notice first.");
        emit autoSetupChanged();
        return;
    }
    DpapiVault::Secrets sec;
    if (!DpapiVault::loadSecrets(m_config->configDir(), &sec) || sec.userSessionB64.isEmpty()) {
        m_autoError = QStringLiteral("No saved Telegram session — sign in with QR Code or Phone + OTP.");
        emit autoSetupChanged();
        return;
    }
    const int effApiId = sec.apiId > 0 ? sec.apiId : (m_config->personalApiIdOverride() > 0 ? m_config->personalApiIdOverride() : AURORA_DESKTOP_API_ID);
    const QString effApiHash = !sec.apiHash.isEmpty() ? sec.apiHash : QStringLiteral(AURORA_DESKTOP_API_HASH);
    if (effApiId <= 0 || effApiHash.isEmpty()) {
        m_autoError = QStringLiteral("Enter your Telegram API ID and API Hash first.");
        emit autoSetupChanged();
        return;
    }

    m_claimedTokens.clear();
    m_autoQrRows.clear();
    m_discoveredChannels.clear();
    m_discoveredBots.clear();
    m_autoWarnings.clear();
    m_autoError.clear();
    m_autoFallbackManual = false;
    m_autoLoggedOut = false;
    m_autoReusedChannel = false;
    m_autoNeedsServerVerify = false;
    m_autoWaitRemainingSec = 0;
    m_autoBotLimitReached = false;
    m_autoDeferredBotsRemaining = 0;
    m_autoFloodWaitSec = 0;
    m_autoFloodReason.clear();
    m_autoCreatedChannelId = m_channelId;
    m_autoCreatedChannelTitle = m_channelTitle;
    m_autoCreatedBotUsernames.clear();
    m_autoConsent = consentAccepted;
    m_pendingKeepSession = true;
    m_pendingForceNew = false;
    m_isQueuedBotRun = false;
    m_pendingAutoAction = QStringLiteral("discover");
    m_pendingAutoMode = QStringLiteral("session");
    m_pendingAutoApiId = effApiId;
    m_pendingAutoApiHash = effApiHash;
    m_pendingAutoPhone.clear();
    m_pendingAutoTitle = m_channelTitle.isEmpty() ? QStringLiteral("AuroraPlay Vault") : m_channelTitle;
    m_pendingAutoBotCount = qBound(1, targetBotCount, 20);
    m_pendingSavedSession = sec.userSessionB64;
    m_autoGotVerifyCode = false;
    m_hasPendingAutoStart = true;
    m_autoStage = QStringLiteral("starting");
    m_autoMessage = QStringLiteral("Scanning your Telegram account using saved session...");
    emit autoSetupChanged();

    ensureSidecarStarted();
    m_api->requestMusicJson("POST", QStringLiteral("/api/personal/link/start"), QJsonObject(), nullptr,
                            [this](const QVariant& data, const QString& err) {
        if (!m_hasPendingAutoStart) return;
        if (err.isEmpty()) {
            const QVariantMap m = data.toMap();
            m_pendingVerifyCode = m.value(QStringLiteral("verify_code")).toString();
            if (const QString bu = m.value(QStringLiteral("bridge_bot_username")).toString(); !bu.isEmpty()) {
                m_bridgeBotUsername = bu;
            }
            emit wizardChanged();
            emit stateChanged();
        }
        m_autoGotVerifyCode = true;
        if (m_sidecarPort > 0) {
            sendPendingAutoStart();
        }
    }, this);
}

void PersonalChannelController::confirmAutoSelection(qint64 channelId, bool createNewChannel,
                                                     const QString& channelTitle,
                                                     const QStringList& reuseBotUsernames,
                                                     int targetBotCount) {
    if (m_sidecarPort <= 0) return;
    QJsonObject body;
    body.insert(QStringLiteral("channel_id"), channelId);
    body.insert(QStringLiteral("create_new_channel"), createNewChannel);
    body.insert(QStringLiteral("channel_title"), channelTitle.trimmed());
    body.insert(QStringLiteral("reuse_bot_usernames"), QJsonArray::fromStringList(reuseBotUsernames));
    body.insert(QStringLiteral("target_bot_count"), qBound(1, targetBotCount, 20));
    m_autoError.clear();
    m_autoMessage = createNewChannel
                        ? QStringLiteral("Creating channel & configuring selected bots...")
                        : QStringLiteral("Reconnecting selected channel & recovering bot tokens...");
    emit autoSetupChanged();

    requestSidecarJson("POST", QStringLiteral("/v1/control/auth/confirm"), body,
                       [this](const QJsonObject&, const QString& err) {
        if (!err.isEmpty()) {
            m_autoError = err;
            emit autoSetupChanged();
        } else {
            m_discoveredChannels.clear();
            m_discoveredBots.clear();
            emit autoSetupChanged();
        }
    });
}

void PersonalChannelController::clearAutoFeedback() {
    if (autoActive()) return;
    m_autoStage = QStringLiteral("idle");
    m_autoMessage.clear();
    m_autoError.clear();
    m_autoWarnings.clear();
    m_autoFallbackManual = false;
    m_autoWaitRemainingSec = 0;
    m_autoBotLimitReached = false;
    m_autoDeferredBotsRemaining = 0;
    m_autoFloodWaitSec = 0;
    m_autoFloodReason.clear();
    m_discoveredChannels.clear();
    m_discoveredBots.clear();
    emit autoSetupChanged();
}

void PersonalChannelController::addBotsAuto(int count) {
    if (!m_config || !m_linked || m_channelId <= 0) return;
    DpapiVault::Secrets sec;
    if (!DpapiVault::loadSecrets(m_config->configDir(), &sec) || sec.userSessionB64.isEmpty()) {
        emit toastRequested(QStringLiteral("No saved Telegram session — use '+ Add Bot Token' or run Setup / Reconnect with 'Save session' enabled."));
        return;
    }
    const int effApiId = sec.apiId > 0 ? sec.apiId : (m_config->personalApiIdOverride() > 0 ? m_config->personalApiIdOverride() : AURORA_DESKTOP_API_ID);
    const QString effApiHash = !sec.apiHash.isEmpty() ? sec.apiHash : QStringLiteral(AURORA_DESKTOP_API_HASH);
    if (effApiId <= 0 || effApiHash.isEmpty()) {
        emit toastRequested(QStringLiteral("Missing Telegram API ID / API Hash in DPAPI vault."));
        return;
    }

    m_claimedTokens.clear();
    m_autoQrRows.clear();
    m_discoveredChannels.clear();
    m_discoveredBots.clear();
    m_autoWarnings.clear();
    m_autoError.clear();
    m_autoFallbackManual = false;
    m_autoLoggedOut = false;
    m_autoWaitRemainingSec = 0;
    m_autoBotLimitReached = false;
    m_autoDeferredBotsRemaining = 0;
    m_autoFloodWaitSec = 0;
    m_autoFloodReason.clear();
    m_autoCreatedChannelId = m_channelId;
    m_autoCreatedChannelTitle = m_channelTitle;
    m_autoCreatedBotUsernames.clear();
    m_pendingAutoAction = QStringLiteral("add_bot");
    m_pendingAutoMode = QStringLiteral("session");
    m_pendingAutoApiId = effApiId;
    m_pendingAutoApiHash = effApiHash;
    m_pendingAutoPhone.clear();
    m_pendingAutoTitle = m_channelTitle;
    m_pendingAutoBotCount = qBound(1, count, 20);
    m_pendingKeepSession = true;
    m_pendingForceNew = false;
    m_pendingSavedSession = sec.userSessionB64;
    m_autoGotVerifyCode = true;
    m_hasPendingAutoStart = true;
    m_autoStage = QStringLiteral("starting");
    m_autoMessage = QStringLiteral("Using saved Telegram session to create & promote %1 new bot(s)...").arg(m_pendingAutoBotCount);
    emit autoSetupChanged();

    ensureSidecarStarted();
    if (m_sidecarPort > 0) {
        sendPendingAutoStart();
    }
}

void PersonalChannelController::schedulePendingBots(int remaining, int target, int delaySec, const QString& reason) {
    if (remaining <= 0) {
        clearPendingBotsInternal(true);
        return;
    }
    const int safeDelay = qMax(10, delaySec);
    m_pendingBotsRemaining = remaining;
    m_pendingBotsTarget = qMax(target, m_botCount + remaining);
    m_pendingBotsNextAt = QDateTime::currentSecsSinceEpoch() + safeDelay;
    m_pendingBotsReason = reason.trimmed();
    m_pendingBotsNeedsAuth = !m_hasSavedUserSession;
    m_pendingBotsFailStreak = 0;
    if (m_config) {
        m_config->setPersonalPendingBots(m_pendingBotsRemaining, m_pendingBotsTarget, m_pendingBotsNextAt, m_pendingBotsReason);
    }
    m_botQueueTimer.start();
    emit botQueueChanged();
}

void PersonalChannelController::clearPendingBotsInternal(bool clearConfig) {
    m_botQueueTimer.stop();
    m_pendingBotsRemaining = 0;
    m_pendingBotsTarget = 0;
    m_pendingBotsNextAt = 0;
    m_pendingBotsReason.clear();
    m_pendingBotsNeedsAuth = false;
    m_pendingBotsFailStreak = 0;
    m_isQueuedBotRun = false;
    if (clearConfig && m_config) {
        m_config->clearPersonalPendingBots();
    }
    emit botQueueChanged();
}

void PersonalChannelController::onBotQueueTick() {
    if (m_pendingBotsRemaining <= 0) {
        m_botQueueTimer.stop();
        return;
    }
    emit botQueueChanged();
    if (autoActive() || m_pendingBotsNeedsAuth) return;
    if (m_pendingBotsNextAt > 0 && QDateTime::currentSecsSinceEpoch() >= m_pendingBotsNextAt) {
        if (!m_linked || m_channelId <= 0) return;
        if (!m_hasSavedUserSession) {
            m_pendingBotsNeedsAuth = true;
            emit botQueueChanged();
            emit toastRequested(QStringLiteral("@BotFather cooldown finished — reconnect to create remaining %1 bot(s).").arg(m_pendingBotsRemaining));
            return;
        }
        m_isQueuedBotRun = true;
        emit toastRequested(QStringLiteral("Cooldown over — auto-creating remaining %1 bot(s)...").arg(m_pendingBotsRemaining));
        addBotsAuto(m_pendingBotsRemaining);
    }
}

void PersonalChannelController::retryPendingBotsNow() {
    if (m_pendingBotsRemaining <= 0) return;
    if (!m_hasSavedUserSession) {
        m_pendingBotsNeedsAuth = true;
        emit botQueueChanged();
        emit toastRequested(QStringLiteral("Sign in with QR / OTP (Save session enabled) to resume creating queued bots."));
        return;
    }
    m_pendingBotsNeedsAuth = false;
    m_pendingBotsFailStreak = 0;
    m_isQueuedBotRun = true;
    emit botQueueChanged();
    addBotsAuto(m_pendingBotsRemaining);
}

void PersonalChannelController::cancelPendingBotsQueue() {
    clearPendingBotsInternal(true);
    emit toastRequested(QStringLiteral("Cancelled queued bot creation."));
}

void PersonalChannelController::addManualBotToken(const QString& token) {
    if (!m_config) return;
    const QString clean = token.trimmed();
    if (clean.isEmpty() || !clean.contains(QLatin1Char(':'))) {
        emit toastRequested(QStringLiteral("Enter a valid bot token from @BotFather (format: 123456:ABC...)"));
        return;
    }
    DpapiVault::Secrets sec;
    DpapiVault::loadSecrets(m_config->configDir(), &sec);
    if (sec.botTokens.contains(clean)) {
        emit toastRequested(QStringLiteral("That bot token is already in your pool."));
        return;
    }
    sec.botTokens.append(clean);
    QString err;
    if (!DpapiVault::saveSecrets(m_config->configDir(), sec, &err)) {
        emit toastRequested(err);
        return;
    }
    m_botCount = sec.botTokens.size();
    m_sidecarConfigured = false;
    emit stateChanged();
    emit toastRequested(QStringLiteral("Added bot token (#%1) — restarting local bot pool...").arg(m_botCount));
    if (m_linked) {
        ensureSidecarStarted();
    }
}

void PersonalChannelController::removeBotAt(int index) {
    if (!m_config) return;
    DpapiVault::Secrets sec;
    if (!DpapiVault::loadSecrets(m_config->configDir(), &sec)) return;
    if (sec.botTokens.size() <= 1) {
        emit toastRequested(QStringLiteral("At least 1 bot is required — use Unlink to remove everything."));
        return;
    }
    if (index < 0 || index >= sec.botTokens.size()) return;
    sec.botTokens.removeAt(index);
    QString err;
    if (!DpapiVault::saveSecrets(m_config->configDir(), sec, &err)) {
        emit toastRequested(err);
        return;
    }
    m_botCount = sec.botTokens.size();
    m_sidecarConfigured = false;
    emit stateChanged();
    emit toastRequested(QStringLiteral("Removed bot — %1 bot(s) remain in pool.").arg(m_botCount));
    if (m_linked) {
        ensureSidecarStarted();
    }
}

void PersonalChannelController::logoutSavedUserSession() {
    if (!m_config) return;
    DpapiVault::Secrets sec;
    if (!DpapiVault::loadSecrets(m_config->configDir(), &sec) || sec.userSessionB64.isEmpty()) {
        m_hasSavedUserSession = false;
        emit stateChanged();
        return;
    }
    const QString saved = sec.userSessionB64;
    const int effApiId = sec.apiId > 0 ? sec.apiId : (m_config->personalApiIdOverride() > 0 ? m_config->personalApiIdOverride() : AURORA_DESKTOP_API_ID);
    const QString effApiHash = !sec.apiHash.isEmpty() ? sec.apiHash : QStringLiteral(AURORA_DESKTOP_API_HASH);

    sec.userSessionB64.clear();
    DpapiVault::saveSecrets(m_config->configDir(), sec);
    m_hasSavedUserSession = false;
    emit stateChanged();

    if (m_sidecarPort > 0 && effApiId > 0 && !effApiHash.isEmpty()) {
        QJsonObject body;
        body.insert(QStringLiteral("api_id"), effApiId);
        body.insert(QStringLiteral("api_hash"), effApiHash);
        body.insert(QStringLiteral("saved_session"), saved);
        requestSidecarJson("POST", QStringLiteral("/v1/control/auth/logout"), body, nullptr);
    }
    emit toastRequested(QStringLiteral("Logged out & deleted saved Telegram session from this PC."));
}

void PersonalChannelController::sendPendingAutoStart() {
    if (!m_hasPendingAutoStart || !m_autoGotVerifyCode || m_sidecarPort <= 0) return;
    m_hasPendingAutoStart = false;

    QJsonObject body;
    body.insert(QStringLiteral("action"), m_pendingAutoAction);
    body.insert(QStringLiteral("mode"), m_pendingAutoMode);
    body.insert(QStringLiteral("api_id"), m_pendingAutoApiId);
    body.insert(QStringLiteral("api_hash"), m_pendingAutoApiHash);
    body.insert(QStringLiteral("phone"), m_pendingAutoPhone);
    body.insert(QStringLiteral("channel_title"), m_pendingAutoTitle);
    body.insert(QStringLiteral("existing_channel_id"), m_autoCreatedChannelId > 0 ? m_autoCreatedChannelId : m_channelId);
    body.insert(QStringLiteral("existing_bot_count"), m_botCount);
    body.insert(QStringLiteral("force_new"), m_pendingForceNew);
    body.insert(QStringLiteral("bot_count"), m_pendingAutoBotCount);
    body.insert(QStringLiteral("bridge_bot_username"), m_bridgeBotUsername);
    body.insert(QStringLiteral("verify_code"), m_pendingVerifyCode);
    body.insert(QStringLiteral("keep_session"), m_pendingKeepSession);
    if (!m_pendingSavedSession.isEmpty()) {
        body.insert(QStringLiteral("saved_session"), m_pendingSavedSession);
    }
    // Clear transient secrets from pending fields immediately after dispatch
    m_pendingAutoApiHash.clear();
    m_pendingSavedSession.clear();

    requestSidecarJson("POST", QStringLiteral("/v1/control/auth/start"), body,
                       [this](const QJsonObject&, const QString& err) {
        if (!err.isEmpty()) {
            m_autoStage = QStringLiteral("failed");
            m_autoError = err;
            m_autoFallbackManual = true;
            emit autoSetupChanged();
            return;
        }
        m_autoPollTimer.start();
        pollAutoSetupStatus();
    });
}

void PersonalChannelController::pollAutoSetupStatus() {
    if (m_sidecarPort <= 0 || m_autoPollBusy) return;
    m_autoPollBusy = true;
    requestSidecarJson("GET", QStringLiteral("/v1/control/auth/status"), {},
                       [this](const QJsonObject& obj, const QString& err) {
        m_autoPollBusy = false;
        if (!err.isEmpty()) return;
        const QJsonObject st = obj.value(QStringLiteral("status")).toObject();
        const QString nextStage = st.value(QStringLiteral("stage")).toString(QStringLiteral("idle"));
        m_autoStage = nextStage;
        m_autoMessage = st.value(QStringLiteral("message")).toString();
        m_autoError = st.value(QStringLiteral("error")).toString();
        m_autoFallbackManual = st.value(QStringLiteral("fallback_to_manual")).toBool(false);
        m_autoLoggedOut = st.value(QStringLiteral("logged_out")).toBool(false);
        m_autoReusedChannel = st.value(QStringLiteral("reused_channel")).toBool(false);
        m_autoNeedsServerVerify = st.value(QStringLiteral("needs_server_verify")).toBool(true);
        m_autoWaitRemainingSec = st.value(QStringLiteral("wait_remaining_sec")).toInt(0);
        m_autoBotLimitReached = st.value(QStringLiteral("bot_limit_reached")).toBool(false);
        m_autoDeferredBotsRemaining = st.value(QStringLiteral("deferred_bots_remaining")).toInt(0);
        m_autoFloodWaitSec = st.value(QStringLiteral("flood_wait_sec")).toInt(0);
        m_autoFloodReason = st.value(QStringLiteral("flood_reason")).toString();
        m_autoCreatedChannelId = st.value(QStringLiteral("channel_id")).toVariant().toLongLong();
        m_autoCreatedChannelTitle = st.value(QStringLiteral("channel_title")).toString();

        m_discoveredChannels = st.value(QStringLiteral("discovered_channels")).toArray().toVariantList();
        m_discoveredBots = st.value(QStringLiteral("discovered_bots")).toArray().toVariantList();
        QStringList warns;
        for (const QJsonValue& v : st.value(QStringLiteral("warnings")).toArray()) warns.append(v.toString());
        m_autoWarnings = warns;

        if (nextStage == QStringLiteral("failed")) {
            if (st.value(QStringLiteral("session_expired")).toBool(false) && m_config) {
                DpapiVault::Secrets sec;
                if (DpapiVault::loadSecrets(m_config->configDir(), &sec) && !sec.userSessionB64.isEmpty()) {
                    sec.userSessionB64.clear();
                    DpapiVault::saveSecrets(m_config->configDir(), sec);
                    m_hasSavedUserSession = false;
                    emit stateChanged();
                }
                if (m_pendingBotsRemaining > 0) {
                    m_pendingBotsNeedsAuth = true;
                    emit botQueueChanged();
                }
            } else if (m_isQueuedBotRun && m_pendingBotsRemaining > 0) {
                ++m_pendingBotsFailStreak;
                if (m_pendingBotsFailStreak >= 3) {
                    m_pendingBotsNeedsAuth = true;
                } else {
                    m_pendingBotsNextAt = QDateTime::currentSecsSinceEpoch() + 60;
                    if (m_config) {
                        m_config->setPersonalPendingBots(m_pendingBotsRemaining, m_pendingBotsTarget, m_pendingBotsNextAt, m_autoError);
                    }
                }
                m_isQueuedBotRun = false;
                emit botQueueChanged();
            }
        }

        QStringList qrRows;
        for (const QJsonValue& v : st.value(QStringLiteral("qr_rows")).toArray()) qrRows.append(v.toString());
        m_autoQrRows = qrRows;

        QStringList unames;
        for (const QJsonValue& v : st.value(QStringLiteral("bot_usernames")).toArray()) unames.append(v.toString());
        m_autoCreatedBotUsernames = unames;

        emit autoSetupChanged();

        if (!autoActive()) {
            m_autoPollTimer.stop();
        }
        if (nextStage == QStringLiteral("completed") && st.value(QStringLiteral("has_claimable")).toBool(false)) {
            claimAutoSetupResult();
        }
    });
}

void PersonalChannelController::claimAutoSetupResult() {
    if (m_autoClaimBusy || m_sidecarPort <= 0) return;
    m_autoClaimBusy = true;
    requestSidecarJson("POST", QStringLiteral("/v1/control/auth/claim"), {},
                       [this](const QJsonObject& obj, const QString& err) {
        m_autoClaimBusy = false;
        if (!err.isEmpty()) {
            m_autoError = err;
            emit autoSetupChanged();
            return;
        }
        QStringList toks;
        for (const QJsonValue& v : obj.value(QStringLiteral("bot_tokens")).toArray()) {
            const QString t = v.toString().trimmed();
            if (!t.isEmpty()) toks.append(t);
        }
        const QString savedSess = obj.value(QStringLiteral("saved_session")).toString().trimmed();
        const QString action = obj.value(QStringLiteral("action")).toString(m_pendingAutoAction);
        const bool reusedCh = obj.value(QStringLiteral("reused_channel")).toBool(false);
        const bool needsVerify = obj.value(QStringLiteral("needs_server_verify")).toBool(true);
        const int deferredRem = obj.value(QStringLiteral("deferred_bots_remaining")).toInt(0);
        const int targetCnt = obj.value(QStringLiteral("target_bot_count")).toInt(0);
        const int floodSec = obj.value(QStringLiteral("flood_wait_sec")).toInt(0);
        const QString floodReason = obj.value(QStringLiteral("flood_reason")).toString();
        const bool botLimit = obj.value(QStringLiteral("bot_limit_reached")).toBool(false);

        if (!savedSess.isEmpty() && m_config) {
            DpapiVault::Secrets sec;
            DpapiVault::loadSecrets(m_config->configDir(), &sec);
            sec.userSessionB64 = savedSess;
            if (DpapiVault::saveSecrets(m_config->configDir(), sec)) {
                m_hasSavedUserSession = true;
                emit stateChanged();
            }
        }
        if (action == QStringLiteral("add_bot") && m_config) {
            const bool wasQueued = m_isQueuedBotRun;
            m_isQueuedBotRun = false;
            DpapiVault::Secrets sec;
            DpapiVault::loadSecrets(m_config->configDir(), &sec);
            int added = 0;
            for (const QString& t : toks) {
                if (!sec.botTokens.contains(t)) {
                    sec.botTokens.append(t);
                    ++added;
                }
            }
            if (added > 0 && DpapiVault::saveSecrets(m_config->configDir(), sec)) {
                m_botCount = sec.botTokens.size();
                m_sidecarConfigured = false;
                emit stateChanged();
                ensureSidecarStarted();
            }
            if (botLimit) {
                clearPendingBotsInternal(true);
                emit toastRequested(QStringLiteral("Telegram account bot limit reached (20 max). Pool has %1 bot(s).").arg(m_botCount));
            } else if (deferredRem > 0) {
                schedulePendingBots(deferredRem, qMax(targetCnt, m_botCount + deferredRem), qMax(10, floodSec), floodReason);
                emit toastRequested(QStringLiteral("Added %1 bot(s)! Waiting %2 to auto-create remaining %3 bot(s).")
                                        .arg(added)
                                        .arg(formatCooldownSeconds(qMax(10, floodSec)))
                                        .arg(deferredRem));
            } else if (wasQueued || m_pendingBotsRemaining > 0) {
                clearPendingBotsInternal(true);
                emit toastRequested(QStringLiteral("All queued bots created! Pool now has %1 bot(s).").arg(m_botCount));
            } else if (added > 0) {
                emit toastRequested(QStringLiteral("Created & promoted %1 new bot(s) — pool now has %2 bot(s)!").arg(added).arg(m_botCount));
            }
            m_autoStage = QStringLiteral("idle");
            emit autoSetupChanged();
            return;
        }

        m_claimedTokens = toks;
        m_autoReusedChannel = reusedCh;
        m_autoNeedsServerVerify = needsVerify;
        m_autoDeferredBotsRemaining = deferredRem;
        m_autoFloodWaitSec = floodSec;
        m_autoFloodReason = floodReason;
        m_autoBotLimitReached = botLimit;
        m_autoCreatedChannelId = obj.value(QStringLiteral("channel_id")).toVariant().toLongLong();
        m_autoCreatedChannelTitle = obj.value(QStringLiteral("channel_title")).toString();
        m_autoLoggedOut = obj.value(QStringLiteral("logged_out")).toBool(m_autoLoggedOut);
        if (botLimit) {
            clearPendingBotsInternal(true);
        } else if (deferredRem > 0) {
            schedulePendingBots(deferredRem, qMax(targetCnt, toks.size() + deferredRem), qMax(10, floodSec), floodReason);
        } else {
            clearPendingBotsInternal(true);
        }
        emit autoSetupChanged();
        emit autoSetupCompleted(m_autoCreatedChannelId, m_autoCreatedChannelTitle, m_autoCreatedBotUsernames);
        if (m_autoConsent) {
            finishAutoSetup(true);
        }
    });
}

void PersonalChannelController::submitAutoCode(const QString& code) {
    QJsonObject body;
    body.insert(QStringLiteral("code"), code.trimmed());
    requestSidecarJson("POST", QStringLiteral("/v1/control/auth/code"), body,
                       [this](const QJsonObject&, const QString& err) {
        if (!err.isEmpty()) {
            m_autoError = err;
            emit autoSetupChanged();
        } else {
            m_autoError.clear();
            m_autoMessage = QStringLiteral("Verifying OTP code...");
            emit autoSetupChanged();
        }
    });
}

void PersonalChannelController::submitAutoPassword(const QString& password) {
    QJsonObject body;
    body.insert(QStringLiteral("password"), password);
    requestSidecarJson("POST", QStringLiteral("/v1/control/auth/password"), body,
                       [this](const QJsonObject&, const QString& err) {
        if (!err.isEmpty()) {
            m_autoError = err;
            emit autoSetupChanged();
        } else {
            m_autoError.clear();
            m_autoMessage = QStringLiteral("Verifying 2FA password...");
            emit autoSetupChanged();
        }
    });
}

void PersonalChannelController::cancelAutoSetup() {
    m_hasPendingAutoStart = false;
    m_autoGotVerifyCode = false;
    m_isQueuedBotRun = false;
    m_pendingAutoApiHash.clear();
    m_autoPollTimer.stop();
    m_claimedTokens.clear();
    m_autoQrRows.clear();
    m_discoveredChannels.clear();
    m_discoveredBots.clear();
    m_autoWaitRemainingSec = 0;
    if (m_sidecarPort > 0) {
        requestSidecarJson("POST", QStringLiteral("/v1/control/auth/cancel"), {}, nullptr);
    }
    m_autoStage = QStringLiteral("cancelled");
    m_autoMessage = QStringLiteral("Auto-setup cancelled.");
    emit autoSetupChanged();
}

void PersonalChannelController::finishAutoSetup(bool consentAccepted) {
    if (!consentAccepted) {
        emit toastRequested(QStringLiteral("Accept the global catalog sync notice to finish linking."));
        return;
    }
    if (!m_claimedTokens.isEmpty()) {
        const QStringList toks = m_claimedTokens;
        m_claimedTokens.clear();
        saveTokensAndStart(toks);
    }
    if (m_autoNeedsServerVerify && !m_pendingVerifyCode.isEmpty()) {
        const QString chRef = m_autoCreatedChannelId > 0
                                  ? QStringLiteral("-100%1").arg(m_autoCreatedChannelId)
                                  : QString();
        verifyLink(m_pendingVerifyCode, chRef, true);
    } else if (m_autoCreatedChannelId > 0) {
        // Reconnected to the exact already-linked channel — skip AP-XXXX re-verify!
        m_linked = true;
        m_channelId = m_autoCreatedChannelId;
        if (!m_autoCreatedChannelTitle.isEmpty()) {
            m_channelTitle = m_autoCreatedChannelTitle;
        }
        if (m_config) {
            m_config->setPersonalChannelId(m_channelId);
            m_config->setPersonalChannelTitle(m_channelTitle);
        }
        emit stateChanged();
        if (m_botCount > 0) {
            ensureSidecarStarted();
        }
        if (m_autoDeferredBotsRemaining > 0) {
            emit toastRequested(QStringLiteral("Reconnected \"%1\" with %2 bot(s) — %3 queued after cooldown.")
                                    .arg(m_channelTitle)
                                    .arg(m_botCount)
                                    .arg(m_autoDeferredBotsRemaining));
        } else {
            emit toastRequested(QStringLiteral("Reconnected \"%1\" with %2 bot(s)!").arg(m_channelTitle).arg(m_botCount));
        }
        emit linkVerified(m_channelId, m_channelTitle);
    }
}
