#include "core/AuroraApiClient.hpp"
#include "core/AppConfigStore.hpp"

#include <QJsonArray>
#include <QJsonDocument>
#include <QUrl>
#include <QUrlQuery>

namespace {
QString bodyPreviewSnippet(const QByteArray& body) {
    QString s = QString::fromUtf8(body.left(200)).simplified();
    if (s.size() > 140) s = s.left(140) + QStringLiteral("...");
    return s;
}

QByteArray safeReadAll(QNetworkReply* reply) {
    return (reply && reply->isOpen() && reply->isReadable()) ? reply->readAll() : QByteArray();
}

void abortReplyCleanly(QPointer<QNetworkReply>& active, QObject* receiver) {
    if (!active) return;
    QNetworkReply* prev = active.data();
    active.clear();
    QObject::disconnect(prev, &QNetworkReply::readyRead, nullptr, nullptr);
    if (receiver) {
        QObject::disconnect(prev, &QNetworkReply::finished, receiver, nullptr);
    }
    QObject::connect(prev, &QNetworkReply::finished, prev, &QObject::deleteLater);
    prev->abort();
    prev->deleteLater();
}
} // namespace

AuroraApiClient::AuroraApiClient(AppConfigStore* config, QObject* parent)
    : QObject(parent), m_config(config) {
    m_nam.setTransferTimeout(20000);
}

QString AuroraApiClient::resolveAbsoluteUrl(const QString& baseUrl, const QString& maybeRelative) {
    const QString s = maybeRelative.trimmed();
    if (s.isEmpty()) return s;
    if (s.startsWith(QStringLiteral("http://"), Qt::CaseInsensitive) ||
        s.startsWith(QStringLiteral("https://"), Qt::CaseInsensitive)) {
        return s;
    }
    if (baseUrl.isEmpty()) return s;
    if (s.startsWith('/')) {
        return baseUrl + s;
    }
    return baseUrl + '/' + s;
}

QNetworkRequest AuroraApiClient::makeRequest(const QString& urlOverrideOrPath, bool withAuth) const {
    const QString base = !m_baseUrlOverride.isEmpty()
                             ? m_baseUrlOverride
                             : (m_config ? m_config->serverUrl() : QStringLiteral("https://oracle.hxdev.in"));
    const QString full = resolveAbsoluteUrl(base, urlOverrideOrPath);
    QNetworkRequest req{QUrl(full)};
    req.setHeader(QNetworkRequest::UserAgentHeader, QStringLiteral("AuroraPlayDesktop/%1").arg(QStringLiteral(AURORAPLAY_DESKTOP_VERSION)));
    req.setRawHeader("Accept", "application/json");
    if (withAuth && m_config) {
        if (!m_config->authToken().isEmpty()) {
            req.setRawHeader("Authorization", "Bearer " + m_config->authToken().toUtf8());
        }
        if (m_config->activeProfileId() > 0) {
            req.setRawHeader("X-Profile-Id", QByteArray::number(m_config->activeProfileId()));
        }
    }
    return req;
}

QString AuroraApiClient::formatHttpFailure(int status, const QString& reasonPhrase, const QUrl& requestUrl, int networkErrorCode, const QString& qtErrorString, const QByteArray& body) {
    const QJsonDocument doc = QJsonDocument::fromJson(body);
    if (doc.isObject()) {
        const QString msg = doc.object().value(QStringLiteral("error")).toString().trimmed();
        if (!msg.isEmpty()) return msg;
    }
    const QString host = requestUrl.host().toLower();
    const QString path = requestUrl.path();
    if (status == 404 && host == QStringLiteral("play.hxdev.in") && path.startsWith(QStringLiteral("/api/app"))) {
        return QStringLiteral("play.hxdev.in hosts the public website only (HTTP 404 on app API). Switch Cluster Server URL to https://oracle.hxdev.in.");
    }
    if (status == 401) {
        return QStringLiteral("Session expired or unauthorized. Please sign in again.");
    }
    if (status >= 400) {
        const QString reason = reasonPhrase.trimmed();
        if (!reason.isEmpty()) {
            return QStringLiteral("HTTP %1 %2 (%3)").arg(status).arg(reason, path.isEmpty() ? requestUrl.toString() : path);
        }
        return QStringLiteral("HTTP %1 on %2").arg(status).arg(path.isEmpty() ? requestUrl.toString() : path);
    }
    if (networkErrorCode != QNetworkReply::NoError && !qtErrorString.trimmed().isEmpty()) {
        return qtErrorString.trimmed();
    }
    return QStringLiteral("Request failed");
}

QString AuroraApiClient::extractError(const QByteArray& body, QNetworkReply* reply) {
    const int status = reply ? reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt() : 0;
    const QString reason = reply ? reply->attribute(QNetworkRequest::HttpReasonPhraseAttribute).toString() : QString();
    const QUrl url = reply ? reply->url() : QUrl();
    const int errCode = reply ? static_cast<int>(reply->error()) : 0;
    const QString qtErr = reply ? reply->errorString() : QString();
    const QString msg = formatHttpFailure(status, reason, url, errCode, qtErr, body);
    qWarning("[API] FAIL %s | http=%d netErr=%d | msg=%s | body=%s",
             qPrintable(url.toString()),
             status,
             errCode,
             qPrintable(msg),
             qPrintable(bodyPreviewSnippet(body)));
    return msg;
}

QVariantMap AuroraApiClient::normalizeTitleMap(const QVariantMap& raw, const QString& baseUrl) {
    QVariantMap out = raw;
    for (const QString& key : {QStringLiteral("poster_url"), QStringLiteral("backdrop_url"), QStringLiteral("thumb_url"), QStringLiteral("best_stream_url"), QStringLiteral("best_download_url")}) {
        const QString val = out.value(key).toString();
        if (!val.isEmpty()) {
            out.insert(key, resolveAbsoluteUrl(baseUrl, val));
        }
    }
    const QString poster = out.value(QStringLiteral("poster_url")).toString();
    const QString thumb = out.value(QStringLiteral("thumb_url")).toString();
    const QString backdrop = out.value(QStringLiteral("backdrop_url")).toString();
    const QString cardImg = !poster.isEmpty() ? poster : (!thumb.isEmpty() ? thumb : backdrop);
    out.insert(QStringLiteral("card_image"), cardImg);
    out.insert(QStringLiteral("hero_image"), !backdrop.isEmpty() ? backdrop : cardImg);
    return out;
}

static QVariantList normalizeTitleArray(const QJsonArray& arr, const QString& baseUrl) {
    QVariantList out;
    out.reserve(arr.size());
    for (const QJsonValue& v : arr) {
        if (v.isObject()) {
            out.append(AuroraApiClient::normalizeTitleMap(v.toObject().toVariantMap(), baseUrl));
        }
    }
    return out;
}

QVariantMap AuroraApiClient::parseHomeResponse(const QByteArray& rawJson, const QString& baseUrl, QString* errOut) {
    const QJsonDocument doc = QJsonDocument::fromJson(rawJson);
    if (!doc.isObject()) {
        if (errOut) *errOut = QStringLiteral("Invalid home payload from server");
        return {};
    }
    const QJsonObject obj = doc.object();
    QVariantMap out = obj.toVariantMap();
    if (obj.contains(QStringLiteral("featured")) && obj.value(QStringLiteral("featured")).isObject()) {
        out.insert(QStringLiteral("featured"), normalizeTitleMap(obj.value(QStringLiteral("featured")).toObject().toVariantMap(), baseUrl));
    }
    for (const QString& key : {QStringLiteral("continue_watching"), QStringLiteral("my_list"), QStringLiteral("recently_added"), QStringLiteral("movies"), QStringLiteral("series")}) {
        out.insert(key, normalizeTitleArray(obj.value(key).toArray(), baseUrl));
    }
    return out;
}

QVariantMap AuroraApiClient::parseDetailResponse(const QByteArray& rawJson, const QString& baseUrl, QString* errOut) {
    const QJsonDocument doc = QJsonDocument::fromJson(rawJson);
    if (!doc.isObject()) {
        if (errOut) *errOut = QStringLiteral("Invalid title detail payload");
        return {};
    }
    const QJsonObject obj = doc.object();
    QVariantMap out = obj.toVariantMap();
    if (obj.value(QStringLiteral("title")).isObject()) {
        out.insert(QStringLiteral("title"), normalizeTitleMap(obj.value(QStringLiteral("title")).toObject().toVariantMap(), baseUrl));
    }
    auto fixFileMap = [&baseUrl](QVariantMap m) {
        for (const QString& k : {QStringLiteral("stream_url"), QStringLiteral("download_url"), QStringLiteral("watch_url"), QStringLiteral("thumb_url")}) {
            if (!m.value(k).toString().isEmpty()) {
                m.insert(k, resolveAbsoluteUrl(baseUrl, m.value(k).toString()));
            }
        }
        return m;
    };
    QVariantList files;
    for (const QJsonValue& fv : obj.value(QStringLiteral("files")).toArray()) {
        if (fv.isObject()) files.append(fixFileMap(fv.toObject().toVariantMap()));
    }
    out.insert(QStringLiteral("files"), files);

    QVariantList subs;
    for (const QJsonValue& sv : obj.value(QStringLiteral("subtitles")).toArray()) {
        if (sv.isObject()) {
            QVariantMap sm = sv.toObject().toVariantMap();
            sm.insert(QStringLiteral("stream_url"), resolveAbsoluteUrl(baseUrl, sm.value(QStringLiteral("stream_url")).toString()));
            subs.append(sm);
        }
    }
    out.insert(QStringLiteral("subtitles"), subs);

    QVariantList seasons;
    for (const QJsonValue& sv : obj.value(QStringLiteral("seasons")).toArray()) {
        if (!sv.isObject()) continue;
        QVariantMap sMap = sv.toObject().toVariantMap();
        QVariantList eps;
        for (const QJsonValue& ev : sv.toObject().value(QStringLiteral("episodes")).toArray()) {
            if (!ev.isObject()) continue;
            const QJsonObject eo = ev.toObject();
            QVariantMap eMap = eo.toVariantMap();
            if (eo.value(QStringLiteral("best_file")).isObject()) {
                eMap.insert(QStringLiteral("best_file"), fixFileMap(eo.value(QStringLiteral("best_file")).toObject().toVariantMap()));
            }
            QVariantList eds;
            for (const QJsonValue& edv : eo.value(QStringLiteral("editions")).toArray()) {
                if (edv.isObject()) eds.append(fixFileMap(edv.toObject().toVariantMap()));
            }
            eMap.insert(QStringLiteral("editions"), eds);
            eps.append(eMap);
        }
        sMap.insert(QStringLiteral("episodes"), eps);
        seasons.append(sMap);
    }
    out.insert(QStringLiteral("seasons"), seasons);
    out.insert(QStringLiteral("similar_titles"), normalizeTitleArray(obj.value(QStringLiteral("similar_titles")).toArray(), baseUrl));
    return out;
}

void AuroraApiClient::fetchServerInfo(const QString& serverUrlOverride) {
    QString base = serverUrlOverride.trimmed();
    while (base.endsWith('/')) base.chop(1);
    if (base.isEmpty()) base = m_config ? m_config->serverUrl() : QStringLiteral("https://oracle.hxdev.in");
    if (!base.startsWith(QStringLiteral("http://"), Qt::CaseInsensitive) &&
        !base.startsWith(QStringLiteral("https://"), Qt::CaseInsensitive)) {
        base.prepend(QStringLiteral("https://"));
    }
    QNetworkReply* reply = m_nam.get(makeRequest(base + QStringLiteral("/api/app/info"), false));
    connect(reply, &QNetworkReply::finished, this, [this, reply]() {
        const QByteArray body = safeReadAll(reply);
        const bool ok = (reply->error() == QNetworkReply::NoError) && reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt() == 200;
        if (!ok) {
            emit serverInfoReceived({}, extractError(body, reply));
            reply->deleteLater();
            return;
        }
        const QJsonDocument doc = QJsonDocument::fromJson(body);
        emit serverInfoReceived(doc.object().toVariantMap(), doc.isObject() ? QString() : QStringLiteral("Invalid server response"));
        reply->deleteLater();
    });
}

void AuroraApiClient::login(const QString& username, const QString& password) {
    QJsonObject payload;
    payload.insert(QStringLiteral("username"), username.trimmed());
    payload.insert(QStringLiteral("password"), password);
    QNetworkRequest req = makeRequest(QStringLiteral("/api/app/login"), false);
    req.setHeader(QNetworkRequest::ContentTypeHeader, QStringLiteral("application/json"));
    QNetworkReply* reply = m_nam.post(req, QJsonDocument(payload).toJson(QJsonDocument::Compact));
    connect(reply, &QNetworkReply::finished, this, [this, reply]() {
        const QByteArray body = safeReadAll(reply);
        const QJsonDocument doc = QJsonDocument::fromJson(body);
        if (reply->error() == QNetworkReply::NoError && doc.isObject() && doc.object().value(QStringLiteral("ok")).toBool()) {
            const QVariantMap map = doc.object().toVariantMap();
            if (m_config) {
                m_config->setAuthToken(map.value(QStringLiteral("token")).toString());
                m_config->setUsername(map.value(QStringLiteral("user")).toString());
                m_config->setDisplayName(map.value(QStringLiteral("display_name")).toString());
                if (!map.value(QStringLiteral("brand_name")).toString().trimmed().isEmpty()) {
                    m_config->setBrandName(map.value(QStringLiteral("brand_name")).toString());
                }
            }
            emit authSucceeded(map);
        } else {
            emit authFailed(extractError(body, reply));
        }
        reply->deleteLater();
    });
}

void AuroraApiClient::registerAccount(const QString& username, const QString& password, const QString& displayName) {
    QJsonObject payload;
    payload.insert(QStringLiteral("username"), username.trimmed());
    payload.insert(QStringLiteral("password"), password);
    payload.insert(QStringLiteral("display_name"), displayName.trimmed());
    QNetworkRequest req = makeRequest(QStringLiteral("/api/app/register"), false);
    req.setHeader(QNetworkRequest::ContentTypeHeader, QStringLiteral("application/json"));
    QNetworkReply* reply = m_nam.post(req, QJsonDocument(payload).toJson(QJsonDocument::Compact));
    connect(reply, &QNetworkReply::finished, this, [this, reply]() {
        const QByteArray body = safeReadAll(reply);
        const QJsonDocument doc = QJsonDocument::fromJson(body);
        if (reply->error() == QNetworkReply::NoError && doc.isObject() && doc.object().value(QStringLiteral("ok")).toBool()) {
            const QVariantMap map = doc.object().toVariantMap();
            if (m_config) {
                m_config->setAuthToken(map.value(QStringLiteral("token")).toString());
                m_config->setUsername(map.value(QStringLiteral("user")).toString());
                m_config->setDisplayName(map.value(QStringLiteral("display_name")).toString());
                if (!map.value(QStringLiteral("brand_name")).toString().trimmed().isEmpty()) {
                    m_config->setBrandName(map.value(QStringLiteral("brand_name")).toString());
                }
            }
            emit authSucceeded(map);
        } else {
            emit authFailed(extractError(body, reply));
        }
        reply->deleteLater();
    });
}

void AuroraApiClient::triggerSync(bool full) {
    QJsonObject payload;
    payload.insert(QStringLiteral("full"), full);
    QNetworkRequest req = makeRequest(QStringLiteral("/api/app/sync"));
    req.setHeader(QNetworkRequest::ContentTypeHeader, QStringLiteral("application/json"));
    QNetworkReply* reply = m_nam.post(req, QJsonDocument(payload).toJson(QJsonDocument::Compact));
    connect(reply, &QNetworkReply::finished, this, [this, reply]() {
        const QByteArray body = safeReadAll(reply);
        const QJsonDocument doc = QJsonDocument::fromJson(body);
        if (reply->error() == QNetworkReply::NoError && doc.isObject()) {
            const QJsonObject sum = doc.object().value(QStringLiteral("summary")).toObject();
            emit syncCompleted(sum.value(QStringLiteral("indexed")).toInt(),
                               sum.value(QStringLiteral("duplicates")).toInt(),
                               QString());
        } else {
            emit syncCompleted(0, 0, extractError(body, reply));
        }
        reply->deleteLater();
    });
}

void AuroraApiClient::fetchHome() {
    const QString base = m_config ? m_config->serverUrl() : QStringLiteral("https://oracle.hxdev.in");
    QNetworkReply* reply = m_nam.get(makeRequest(QStringLiteral("/api/app/home")));
    connect(reply, &QNetworkReply::finished, this, [this, reply, base]() {
        const QByteArray body = safeReadAll(reply);
        if (reply->error() != QNetworkReply::NoError) {
            emit homeReceived({}, extractError(body, reply));
            reply->deleteLater();
            return;
        }
        QString err;
        const QVariantMap data = parseHomeResponse(body, base, &err);
        emit homeReceived(data, err);
        reply->deleteLater();
    });
}

void AuroraApiClient::searchCatalog(const QString& query, const QString& mediaType, const QString& genre, int limit, int offset) {
    const QString base = !m_baseUrlOverride.isEmpty()
                             ? m_baseUrlOverride
                             : (m_config ? m_config->serverUrl() : QStringLiteral("https://oracle.hxdev.in"));
    QUrlQuery q;
    if (!query.trimmed().isEmpty()) q.addQueryItem(QStringLiteral("q"), query.trimmed());
    if (!mediaType.trimmed().isEmpty()) q.addQueryItem(QStringLiteral("type"), mediaType.trimmed());
    if (!genre.trimmed().isEmpty()) q.addQueryItem(QStringLiteral("genre"), genre.trimmed());
    q.addQueryItem(QStringLiteral("limit"), QString::number(qMax(1, limit)));
    q.addQueryItem(QStringLiteral("offset"), QString::number(qMax(0, offset)));
    const QString path = QStringLiteral("/api/app/catalog?") + q.toString(QUrl::FullyEncoded);
    const quint64 seq = ++m_catalogReqSeq;
    if (offset == 0 && m_activeCatalogReply) {
        abortReplyCleanly(m_activeCatalogReply, this);
    }
    QNetworkReply* reply = m_nam.get(makeRequest(path));
    if (offset == 0) {
        m_activeCatalogReply = reply;
    }
    connect(reply, &QNetworkReply::finished, this, [this, reply, base, offset, seq]() {
        if (seq != m_catalogReqSeq) {
            reply->deleteLater();
            return;
        }
        const QByteArray body = safeReadAll(reply);
        const QJsonDocument doc = QJsonDocument::fromJson(body);
        if (reply->error() != QNetworkReply::NoError || !doc.isObject()) {
            emit catalogReceived({}, 0, offset, extractError(body, reply));
            reply->deleteLater();
            return;
        }
        const QJsonObject obj = doc.object();
        emit catalogReceived(normalizeTitleArray(obj.value(QStringLiteral("items")).toArray(), base), obj.value(QStringLiteral("total")).toInt(), offset, QString());
        reply->deleteLater();
    });
}

void AuroraApiClient::quickSearchCatalog(const QString& query, int limit) {
    const QString base = !m_baseUrlOverride.isEmpty()
                             ? m_baseUrlOverride
                             : (m_config ? m_config->serverUrl() : QStringLiteral("https://oracle.hxdev.in"));
    const QString trimmed = query.trimmed();
    const quint64 seq = ++m_quickSearchReqSeq;
    if (m_activeQuickSearchReply) {
        abortReplyCleanly(m_activeQuickSearchReply, this);
    }
    if (trimmed.isEmpty()) {
        emit quickSearchReceived({}, 0, QString());
        return;
    }
    QUrlQuery q;
    q.addQueryItem(QStringLiteral("q"), trimmed);
    q.addQueryItem(QStringLiteral("limit"), QString::number(qBound(1, limit, 60)));
    q.addQueryItem(QStringLiteral("offset"), QStringLiteral("0"));
    const QString path = QStringLiteral("/api/app/catalog?") + q.toString(QUrl::FullyEncoded);
    QNetworkReply* reply = m_nam.get(makeRequest(path));
    m_activeQuickSearchReply = reply;
    connect(reply, &QNetworkReply::finished, this, [this, reply, base, seq]() {
        if (seq != m_quickSearchReqSeq) {
            reply->deleteLater();
            return;
        }
        const QByteArray body = safeReadAll(reply);
        const QJsonDocument doc = QJsonDocument::fromJson(body);
        if (reply->error() != QNetworkReply::NoError || !doc.isObject()) {
            emit quickSearchReceived({}, 0, extractError(body, reply));
            reply->deleteLater();
            return;
        }
        const QJsonObject obj = doc.object();
        emit quickSearchReceived(normalizeTitleArray(obj.value(QStringLiteral("items")).toArray(), base), obj.value(QStringLiteral("total")).toInt(), QString());
        reply->deleteLater();
    });
}

void AuroraApiClient::fetchTitleDetail(qint64 titleId) {
    const QString base = !m_baseUrlOverride.isEmpty()
                             ? m_baseUrlOverride
                             : (m_config ? m_config->serverUrl() : QStringLiteral("https://oracle.hxdev.in"));
    const quint64 seq = ++m_detailReqSeq;
    if (m_activeDetailReply) {
        abortReplyCleanly(m_activeDetailReply, this);
    }
    QNetworkReply* reply = m_nam.get(makeRequest(QStringLiteral("/api/app/title/%1").arg(titleId)));
    m_activeDetailReply = reply;
    connect(reply, &QNetworkReply::finished, this, [this, reply, base, titleId, seq]() {
        if (seq != m_detailReqSeq) {
            reply->deleteLater();
            return;
        }
        const QByteArray body = safeReadAll(reply);
        if (reply->error() != QNetworkReply::NoError) {
            emit titleDetailReceived(titleId, {}, extractError(body, reply));
            reply->deleteLater();
            return;
        }
        QString err;
        const QVariantMap detail = parseDetailResponse(body, base, &err);
        emit titleDetailReceived(titleId, detail, err);
        reply->deleteLater();
    });
}

void AuroraApiClient::saveProgress(qint64 titleId, int msgId, qint64 positionMs, qint64 durationMs) {
    if (titleId <= 0 || msgId <= 0) return;
    QJsonObject payload;
    payload.insert(QStringLiteral("title_id"), titleId);
    payload.insert(QStringLiteral("msg_id"), msgId);
    payload.insert(QStringLiteral("position_ms"), positionMs);
    payload.insert(QStringLiteral("duration_ms"), durationMs);
    QNetworkRequest req = makeRequest(QStringLiteral("/api/app/progress"));
    req.setHeader(QNetworkRequest::ContentTypeHeader, QStringLiteral("application/json"));
    QNetworkReply* reply = m_nam.post(req, QJsonDocument(payload).toJson(QJsonDocument::Compact));
    connect(reply, &QNetworkReply::finished, this, [reply]() {
        if (reply->error() != QNetworkReply::NoError) {
            extractError(safeReadAll(reply), reply);
        }
        reply->deleteLater();
    });
}

void AuroraApiClient::deleteProgress(qint64 titleId) {
    QNetworkReply* reply = m_nam.deleteResource(makeRequest(QStringLiteral("/api/app/progress/%1").arg(titleId)));
    connect(reply, &QNetworkReply::finished, this, [this, reply, titleId]() {
        const QByteArray body = safeReadAll(reply);
        emit progressDeleted(titleId, reply->error() == QNetworkReply::NoError ? QString() : extractError(body, reply));
        reply->deleteLater();
    });
}

void AuroraApiClient::setWatchlist(qint64 titleId, bool add) {
    const QNetworkRequest req = makeRequest(QStringLiteral("/api/app/watchlist/%1").arg(titleId));
    QNetworkReply* reply = add ? m_nam.post(req, QByteArray()) : m_nam.deleteResource(req);
    connect(reply, &QNetworkReply::finished, this, [this, reply, titleId, add]() {
        const QByteArray body = safeReadAll(reply);
        emit watchlistUpdated(titleId, add, reply->error() == QNetworkReply::NoError ? QString() : extractError(body, reply));
        reply->deleteLater();
    });
}

void AuroraApiClient::fetchProfiles() {
    QNetworkReply* reply = m_nam.get(makeRequest(QStringLiteral("/api/app/profiles")));
    connect(reply, &QNetworkReply::finished, this, [this, reply]() {
        const QByteArray body = safeReadAll(reply);
        const QJsonDocument doc = QJsonDocument::fromJson(body);
        if (reply->error() != QNetworkReply::NoError || !doc.isObject()) {
            emit profilesReceived({}, false, extractError(body, reply));
            reply->deleteLater();
            return;
        }
        const QJsonObject obj = doc.object();
        emit profilesReceived(obj.value(QStringLiteral("profiles")).toArray().toVariantList(), obj.value(QStringLiteral("can_change_password")).toBool(), QString());
        reply->deleteLater();
    });
}

void AuroraApiClient::createProfile(const QString& name, const QString& avatarId, const QString& pin, bool isKids) {
    QJsonObject payload;
    payload.insert(QStringLiteral("name"), name.trimmed());
    payload.insert(QStringLiteral("avatar_id"), avatarId);
    if (!pin.trimmed().isEmpty()) payload.insert(QStringLiteral("pin"), pin.trimmed());
    payload.insert(QStringLiteral("is_kids"), isKids);
    QNetworkRequest req = makeRequest(QStringLiteral("/api/app/profiles"));
    req.setHeader(QNetworkRequest::ContentTypeHeader, QStringLiteral("application/json"));
    QNetworkReply* reply = m_nam.post(req, QJsonDocument(payload).toJson(QJsonDocument::Compact));
    connect(reply, &QNetworkReply::finished, this, [this, reply]() {
        const QByteArray body = safeReadAll(reply);
        const QJsonDocument doc = QJsonDocument::fromJson(body);
        if (reply->error() == QNetworkReply::NoError && doc.isObject() && doc.object().value(QStringLiteral("ok")).toBool()) {
            emit profileMutated(doc.object().value(QStringLiteral("profile")).toObject().toVariantMap(), QString());
        } else {
            emit profileMutated({}, extractError(body, reply));
        }
        reply->deleteLater();
    });
}

void AuroraApiClient::updateProfile(int profileId, const QString& name, const QString& avatarId, const QString& pin, bool clearPin, bool isKids) {
    QJsonObject payload;
    payload.insert(QStringLiteral("name"), name.trimmed());
    payload.insert(QStringLiteral("avatar_id"), avatarId);
    payload.insert(QStringLiteral("is_kids"), isKids);
    if (clearPin) {
        payload.insert(QStringLiteral("clear_pin"), true);
    } else if (!pin.trimmed().isEmpty()) {
        payload.insert(QStringLiteral("pin"), pin.trimmed());
    }
    QNetworkRequest req = makeRequest(QStringLiteral("/api/app/profiles/%1").arg(profileId));
    req.setHeader(QNetworkRequest::ContentTypeHeader, QStringLiteral("application/json"));
    QNetworkReply* reply = m_nam.put(req, QJsonDocument(payload).toJson(QJsonDocument::Compact));
    connect(reply, &QNetworkReply::finished, this, [this, reply]() {
        const QByteArray body = safeReadAll(reply);
        const QJsonDocument doc = QJsonDocument::fromJson(body);
        if (reply->error() == QNetworkReply::NoError && doc.isObject() && doc.object().value(QStringLiteral("ok")).toBool()) {
            emit profileMutated(doc.object().value(QStringLiteral("profile")).toObject().toVariantMap(), QString());
        } else {
            emit profileMutated({}, extractError(body, reply));
        }
        reply->deleteLater();
    });
}

void AuroraApiClient::deleteProfile(int profileId) {
    QNetworkReply* reply = m_nam.deleteResource(makeRequest(QStringLiteral("/api/app/profiles/%1").arg(profileId)));
    connect(reply, &QNetworkReply::finished, this, [this, reply, profileId]() {
        const QByteArray body = safeReadAll(reply);
        emit profileDeleted(profileId, reply->error() == QNetworkReply::NoError ? QString() : extractError(body, reply));
        reply->deleteLater();
    });
}

void AuroraApiClient::verifyProfilePin(int profileId, const QString& pin) {
    QJsonObject payload;
    payload.insert(QStringLiteral("pin"), pin.trimmed());
    QNetworkRequest req = makeRequest(QStringLiteral("/api/app/profiles/%1/verify-pin").arg(profileId));
    req.setHeader(QNetworkRequest::ContentTypeHeader, QStringLiteral("application/json"));
    QNetworkReply* reply = m_nam.post(req, QJsonDocument(payload).toJson(QJsonDocument::Compact));
    connect(reply, &QNetworkReply::finished, this, [this, reply, profileId]() {
        const QByteArray body = safeReadAll(reply);
        const QJsonDocument doc = QJsonDocument::fromJson(body);
        const bool ok = reply->error() == QNetworkReply::NoError && doc.isObject() && doc.object().value(QStringLiteral("ok")).toBool();
        emit profilePinVerified(profileId, ok, ok ? QString() : extractError(body, reply));
        reply->deleteLater();
    });
}

void AuroraApiClient::changePassword(const QString& currentPassword, const QString& newPassword) {
    QJsonObject payload;
    payload.insert(QStringLiteral("current_password"), currentPassword);
    payload.insert(QStringLiteral("new_password"), newPassword);
    QNetworkRequest req = makeRequest(QStringLiteral("/api/app/password"));
    req.setHeader(QNetworkRequest::ContentTypeHeader, QStringLiteral("application/json"));
    QNetworkReply* reply = m_nam.post(req, QJsonDocument(payload).toJson(QJsonDocument::Compact));
    connect(reply, &QNetworkReply::finished, this, [this, reply]() {
        const QByteArray body = safeReadAll(reply);
        const bool ok = reply->error() == QNetworkReply::NoError;
        emit passwordChanged(ok, ok ? QString() : extractError(body, reply));
        reply->deleteLater();
    });
}

void AuroraApiClient::fetchLiveFilters() {
    QNetworkReply* reply = m_nam.get(makeRequest(QStringLiteral("/api/app/live/filters")));
    connect(reply, &QNetworkReply::finished, this, [this, reply]() {
        const QByteArray body = safeReadAll(reply);
        const QJsonDocument doc = QJsonDocument::fromJson(body);
        if (reply->error() != QNetworkReply::NoError || !doc.isObject()) {
            emit liveFiltersReceived({}, extractError(body, reply));
            reply->deleteLater();
            return;
        }
        emit liveFiltersReceived(doc.object().toVariantMap(), QString());
        reply->deleteLater();
    });
}

void AuroraApiClient::fetchLiveChannels(const QString& category, const QString& country, const QString& query, bool favoritesOnly, bool hideGeo, int limit, int offset) {
    QUrlQuery q;
    if (!category.trimmed().isEmpty()) q.addQueryItem(QStringLiteral("category"), category.trimmed());
    if (!country.trimmed().isEmpty()) q.addQueryItem(QStringLiteral("country"), country.trimmed());
    if (!query.trimmed().isEmpty()) q.addQueryItem(QStringLiteral("q"), query.trimmed());
    if (favoritesOnly) q.addQueryItem(QStringLiteral("favorites"), QStringLiteral("true"));
    if (hideGeo) q.addQueryItem(QStringLiteral("hide_geo"), QStringLiteral("true"));
    q.addQueryItem(QStringLiteral("limit"), QString::number(qBound(1, limit, 120)));
    q.addQueryItem(QStringLiteral("offset"), QString::number(qMax(0, offset)));
    const QString path = QStringLiteral("/api/app/live/channels?") + q.toString(QUrl::FullyEncoded);
    const quint64 seq = ++m_liveReqSeq;
    QNetworkReply* reply = m_nam.get(makeRequest(path));
    connect(reply, &QNetworkReply::finished, this, [this, reply, offset, seq]() {
        if (seq != m_liveReqSeq) {
            reply->deleteLater();
            return;
        }
        const QByteArray body = safeReadAll(reply);
        const QJsonDocument doc = QJsonDocument::fromJson(body);
        if (reply->error() != QNetworkReply::NoError || !doc.isObject()) {
            emit liveChannelsReceived({}, 0, offset, false, true, extractError(body, reply));
            reply->deleteLater();
            return;
        }
        const QJsonObject obj = doc.object();
        emit liveChannelsReceived(
            obj.value(QStringLiteral("items")).toArray().toVariantList(),
            obj.value(QStringLiteral("total")).toInt(),
            offset,
            obj.value(QStringLiteral("has_more")).toBool(),
            obj.value(QStringLiteral("enabled")).toBool(true),
            QString());
        reply->deleteLater();
    });
}

void AuroraApiClient::fetchLiveEpg(const QString& channelId) {
    const QString encoded = QString::fromUtf8(QUrl::toPercentEncoding(channelId));
    QNetworkReply* reply = m_nam.get(makeRequest(QStringLiteral("/api/app/live/epg/") + encoded));
    connect(reply, &QNetworkReply::finished, this, [this, reply, channelId]() {
        const QByteArray body = safeReadAll(reply);
        const QJsonDocument doc = QJsonDocument::fromJson(body);
        if (reply->error() != QNetworkReply::NoError || !doc.isObject()) {
            emit liveEpgReceived(channelId, {}, extractError(body, reply));
            reply->deleteLater();
            return;
        }
        emit liveEpgReceived(channelId, doc.object().toVariantMap(), QString());
        reply->deleteLater();
    });
}

void AuroraApiClient::setLiveFavorite(const QString& channelId, bool add) {
    const QString encoded = QString::fromUtf8(QUrl::toPercentEncoding(channelId));
    const QNetworkRequest req = makeRequest(QStringLiteral("/api/app/live/favorites/") + encoded);
    QNetworkReply* reply = add ? m_nam.post(req, QByteArray()) : m_nam.deleteResource(req);
    connect(reply, &QNetworkReply::finished, this, [this, reply, channelId, add]() {
        const QByteArray body = safeReadAll(reply);
        emit liveFavoriteUpdated(channelId, add, reply->error() == QNetworkReply::NoError ? QString() : extractError(body, reply));
        reply->deleteLater();
    });
}

QString AuroraApiClient::currentBaseUrl() const {
    QString base = m_baseUrlOverride.trimmed();
    if (base.isEmpty()) {
        base = m_config ? m_config->serverUrl() : QStringLiteral("https://oracle.hxdev.in");
    }
    while (base.endsWith('/')) {
        base.chop(1);
    }
    return base;
}

QString AuroraApiClient::buildMusicStreamUrl(const QString& songId, const QString& rawProxyUrl) const {
    const QString base = currentBaseUrl();
    const QString trimmedProxy = rawProxyUrl.trimmed();
    if (!trimmedProxy.isEmpty()) {
        return resolveAbsoluteUrl(base, trimmedProxy);
    }
    if (songId.trimmed().isEmpty()) {
        return {};
    }
    QUrlQuery q;
    if (m_config && !m_config->authToken().isEmpty()) {
        q.addQueryItem(QStringLiteral("token"), m_config->authToken());
    }
    if (m_config && m_config->activeProfileId() > 0) {
        q.addQueryItem(QStringLiteral("profile_id"), QString::number(m_config->activeProfileId()));
    }
    const QString encodedId = QString::fromUtf8(QUrl::toPercentEncoding(songId.trimmed()));
    const QString qs = q.toString(QUrl::FullyEncoded);
    return base + QStringLiteral("/api/music/stream/") + encodedId + (qs.isEmpty() ? QString() : (QLatin1Char('?') + qs));
}

QNetworkReply* AuroraApiClient::getMusicFile(const QString& urlOrPath) {
    const QString trimmed = urlOrPath.trimmed();
    const bool isServerRelative = trimmed.startsWith('/') || trimmed.startsWith(currentBaseUrl(), Qt::CaseInsensitive);
    QNetworkRequest req = makeRequest(trimmed, isServerRelative);
    return m_nam.get(req);
}

void AuroraApiClient::prefetchRange(const QString& urlOrPath, qint64 maxBytes) {
    const QString trimmed = urlOrPath.trimmed();
    if (trimmed.isEmpty() || maxBytes <= 0) return;
    const bool isServerRelative = trimmed.startsWith('/') || trimmed.startsWith(currentBaseUrl(), Qt::CaseInsensitive);
    QNetworkRequest req = makeRequest(trimmed, isServerRelative);
    req.setRawHeader("Range", QStringLiteral("bytes=0-%1").arg(maxBytes - 1).toUtf8());
    QNetworkReply* reply = m_nam.get(req);
    connect(reply, &QNetworkReply::finished, reply, &QObject::deleteLater);
    connect(reply, &QNetworkReply::readyRead, reply, [reply, maxBytes]() {
        if (reply->bytesAvailable() >= maxBytes) {
            (void)safeReadAll(reply);
            QObject::disconnect(reply, &QNetworkReply::readyRead, reply, nullptr);
            reply->abort();
        }
    });
}

QNetworkReply* AuroraApiClient::openEventStream(const QString& pathAndQuery) {
    QNetworkRequest req = makeRequest(pathAndQuery, true);
    req.setRawHeader("Accept", "text/event-stream");
    req.setRawHeader("Cache-Control", "no-cache");
    req.setTransferTimeout(0);
    return m_nam.get(req);
}

QNetworkReply* AuroraApiClient::requestMusicJson(const QByteArray& method,
                                                 const QString& pathAndQuery,
                                                 const QJsonValue& jsonBody,
                                                 quint64* seqTracker,
                                                 MusicJsonCallback cb,
                                                 QObject* receiver) {
    const quint64 expectedSeq = seqTracker ? ++(*seqTracker) : 0;
    QNetworkRequest req = makeRequest(pathAndQuery, true);
    QByteArray payload;
    if (!jsonBody.isUndefined() && !jsonBody.isNull()) {
        req.setHeader(QNetworkRequest::ContentTypeHeader, QStringLiteral("application/json"));
        if (jsonBody.isObject()) {
            payload = QJsonDocument(jsonBody.toObject()).toJson(QJsonDocument::Compact);
        } else if (jsonBody.isArray()) {
            payload = QJsonDocument(jsonBody.toArray()).toJson(QJsonDocument::Compact);
        }
    }

    const QByteArray upperMethod = method.toUpper();
    QNetworkReply* reply = nullptr;
    if (upperMethod == "POST") {
        reply = m_nam.post(req, payload);
    } else if (upperMethod == "PUT") {
        reply = m_nam.put(req, payload);
    } else if (upperMethod == "DELETE") {
        reply = m_nam.deleteResource(req);
    } else {
        reply = m_nam.get(req);
    }

    QPointer<QObject> guard(receiver ? receiver : this);
    QPointer<AuroraApiClient> selfGuard(this);
    connect(reply, &QNetworkReply::finished, reply, &QObject::deleteLater);
    connect(reply, &QNetworkReply::finished, guard.data(), [selfGuard, guard, reply, seqTracker, expectedSeq, cb]() {
        if (!guard || !selfGuard) {
            return;
        }
        if (seqTracker && expectedSeq != *seqTracker) {
            return;
        }
        const QByteArray body = safeReadAll(reply);
        const QJsonDocument doc = QJsonDocument::fromJson(body);
        if (reply->error() == QNetworkReply::NoError && doc.isObject()) {
            const QJsonObject obj = doc.object();
            if (obj.value(QStringLiteral("ok")).toBool(true)) {
                const QJsonValue dataVal = obj.contains(QStringLiteral("data"))
                                               ? obj.value(QStringLiteral("data"))
                                               : QJsonValue(obj);
                if (cb) cb(dataVal.toVariant(), QString());
                return;
            }
            const QString apiErr = obj.value(QStringLiteral("error")).toString().trimmed();
            if (cb) cb(QVariant(), apiErr.isEmpty() ? QStringLiteral("Music request failed") : apiErr);
            return;
        }
        if (cb) cb(QVariant(), extractError(body, reply));
    });
    return reply;
}
