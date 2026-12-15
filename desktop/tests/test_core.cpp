#include "AuroraCoreTests.hpp"

#include <QtTest>

#include <QTcpServer>
#include <QTcpSocket>
#include <QTemporaryDir>
#include <QTimer>
#include <QNetworkAccessManager>
#include <QNetworkReply>

#include "core/AppConfigStore.hpp"
#include "core/AppController.hpp"
#include "core/AuroraApiClient.hpp"
#include "core/DesktopUpdater.hpp"
#include "core/DownloadManager.hpp"
#include "core/LocalFailoverProxy.hpp"
#include "core/ThumbnailImageProvider.hpp"

void AuroraCoreTests::configStorePersistenceAndNormalization() {
    QTemporaryDir tmp;
    QVERIFY(tmp.isValid());

    {
        AppConfigStore store(tmp.path());
        QCOMPARE(store.serverUrl(), QStringLiteral("https://oracle.hxdev.in"));
        QCOMPARE(store.themeMode(), QStringLiteral("light"));
        // Server URL is pinned to oracle.hxdev.in like Android BuildConfig.DEFAULT_SERVER_URL
        store.setServerUrl(QStringLiteral("custom.hxdev.in///"));
        QCOMPARE(store.serverUrl(), QStringLiteral("https://oracle.hxdev.in"));
        store.setAuthToken(QStringLiteral("tok_abc"));
        store.setActiveProfileId(7);
        store.setThemeMode(QStringLiteral("dark"));
        store.setPlayerEngine(QStringLiteral("mpv"));
        store.setVolume(88.5);
    }

    AppConfigStore reloaded(tmp.path());
    QCOMPARE(reloaded.serverUrl(), QStringLiteral("https://oracle.hxdev.in"));
    QCOMPARE(reloaded.authToken(), QStringLiteral("tok_abc"));
    QCOMPARE(reloaded.activeProfileId(), 7);
    QCOMPARE(reloaded.themeMode(), QStringLiteral("dark"));
    QCOMPARE(reloaded.playerEngine(), QStringLiteral("mpv"));
    QVERIFY(qAbs(reloaded.volume() - 88.5) < 0.01);

    reloaded.clearSession();
    QVERIFY(reloaded.authToken().isEmpty());
    QCOMPARE(reloaded.activeProfileId(), 0);
}

void AuroraCoreTests::apiJsonParsingNormalizesRelativeMediaUrls() {
    const QByteArray homeJson = R"({
        "brand_name": "AuroraPlay",
        "live_tv_enabled": true,
        "cluster_workers": 19,
        "stream_tier1_urls": ["https://node3.hxdev.in"],
        "featured": {
            "id": 101,
            "title": "Dune: Part Two",
            "poster_url": "/api/app/thumb/55?token=x",
            "backdrop_url": "https://image.tmdb.org/t/p/w1280/bg.jpg"
        },
        "continue_watching": [
            {"id": 102, "title": "Interstellar", "poster_url": "/api/app/thumb/56?token=x"}
        ]
    })";
    QString err;
    const QVariantMap home = AuroraApiClient::parseHomeResponse(homeJson, QStringLiteral("https://oracle.hxdev.in"), &err);
    QVERIFY(err.isEmpty());
    QCOMPARE(home.value(QStringLiteral("cluster_workers")).toInt(), 19);
    const QVariantMap feat = home.value(QStringLiteral("featured")).toMap();
    QCOMPARE(feat.value(QStringLiteral("poster_url")).toString(), QStringLiteral("https://oracle.hxdev.in/api/app/thumb/55?token=x"));
    QCOMPARE(feat.value(QStringLiteral("hero_image")).toString(), QStringLiteral("https://image.tmdb.org/t/p/w1280/bg.jpg"));
    QCOMPARE(home.value(QStringLiteral("continue_watching")).toList().size(), 1);
}

void AuroraCoreTests::apiErrorFormattingHandlesPlayHostAndJson() {
    const QString jsonErr = AuroraApiClient::formatHttpFailure(
        409, QStringLiteral("Conflict"), QUrl(QStringLiteral("https://oracle.hxdev.in/api/app/register")),
        QNetworkReply::ContentConflictError, QStringLiteral("ignored"), R"({"error":"Username is already taken"})");
    QCOMPARE(jsonErr, QStringLiteral("Username is already taken"));

    const QString play404 = AuroraApiClient::formatHttpFailure(
        404, QString(), QUrl(QStringLiteral("https://play.hxdev.in/api/app/register")),
        QNetworkReply::ContentNotFoundError, QStringLiteral("Error transferring https://play.hxdev.in/api/app/register - server replied: "),
        QByteArray("<!DOCTYPE HTML><html><body>Not Found</body></html>"));
    QVERIFY(play404.contains(QStringLiteral("oracle.hxdev.in")));

    const QString bare502 = AuroraApiClient::formatHttpFailure(
        502, QString(), QUrl(QStringLiteral("https://oracle.hxdev.in/api/app/login")),
        QNetworkReply::UnknownNetworkError, QStringLiteral("Error transferring ... - server replied: "), QByteArray());
    QCOMPARE(bare502, QStringLiteral("HTTP 502 on /api/app/login"));
}

void AuroraCoreTests::downloadSegmentPlanningAndFilenameSanitization() {
    QCOMPARE(DownloadManager::sanitizeFileName(QStringLiteral("Movie: Title / 4K?.mkv")), QStringLiteral("Movie_ Title _ 4K_.mkv"));
    const auto smallSegs = DownloadManager::planSegments(1024 * 1024, 4);
    QCOMPARE(smallSegs.size(), 1);
    QCOMPARE(smallSegs.first().end, qint64(1024 * 1024 - 1));

    const auto bigSegs = DownloadManager::planSegments(40LL * 1024 * 1024, 4);
    QCOMPARE(bigSegs.size(), 4);
    QCOMPARE(bigSegs.first().start, qint64(0));
    QCOMPARE(bigSegs.last().end, qint64(40LL * 1024 * 1024 - 1));
}

void AuroraCoreTests::versionComparisonLogic() {
    QCOMPARE(DesktopUpdater::compareVersions(QStringLiteral("1.0.0"), QStringLiteral("1.0.1")), -1);
    QCOMPARE(DesktopUpdater::compareVersions(QStringLiteral("v1.2.0"), QStringLiteral("1.2.0")), 0);
    QCOMPARE(DesktopUpdater::compareVersions(QStringLiteral("1.10.0"), QStringLiteral("1.2.9")), 1);
}

void AuroraCoreTests::localFailoverProxyRecoversOnMidStreamDrop() {
    QByteArray fullPayload(2048, '\0');
    for (int i = 0; i < fullPayload.size(); ++i) {
        fullPayload[i] = static_cast<char>('A' + (i % 26));
    }

    QTcpServer node1;
    QVERIFY(node1.listen(QHostAddress::LocalHost, 0));
    connect(&node1, &QTcpServer::newConnection, &node1, [&]() {
        QTcpSocket* s = node1.nextPendingConnection();
        connect(s, &QTcpSocket::readyRead, s, [&, s]() {
            s->readAll();
            QByteArray resp;
            resp += "HTTP/1.1 200 OK\r\nContent-Type: video/x-matroska\r\nAccept-Ranges: bytes\r\nContent-Length: " + QByteArray::number(fullPayload.size()) + "\r\nConnection: close\r\n\r\n";
            resp += fullPayload.left(512);
            s->write(resp);
            s->disconnectFromHost();
        });
        connect(s, &QTcpSocket::disconnected, s, &QObject::deleteLater);
    });

    QTcpServer node2;
    QVERIFY(node2.listen(QHostAddress::LocalHost, 0));
    QByteArray node2ReqRaw;
    connect(&node2, &QTcpServer::newConnection, &node2, [&]() {
        QTcpSocket* s = node2.nextPendingConnection();
        auto* reqBuf = new QByteArray();
        connect(s, &QTcpSocket::readyRead, s, [&, s, reqBuf]() {
            reqBuf->append(s->readAll());
            if (!reqBuf->contains("\r\n\r\n")) return;
            node2ReqRaw = *reqBuf;
            delete reqBuf;
            const QByteArray lower = node2ReqRaw.toLower();
            qint64 start = 0;
            const int eq = lower.indexOf("range: bytes=");
            if (eq >= 0) {
                const int dash = lower.indexOf('-', eq + 13);
                if (dash > eq + 13) {
                    start = lower.mid(eq + 13, dash - (eq + 13)).toLongLong();
                }
            }
            const QByteArray slice = fullPayload.mid(static_cast<int>(start));
            QByteArray resp;
            resp += (start > 0) ? "HTTP/1.1 206 Partial Content\r\n" : "HTTP/1.1 200 OK\r\n";
            resp += "Content-Type: video/x-matroska\r\nAccept-Ranges: bytes\r\nContent-Length: " + QByteArray::number(slice.size()) + "\r\n";
            if (start > 0) {
                resp += QStringLiteral("Content-Range: bytes %1-%2/%3\r\n").arg(start).arg(fullPayload.size() - 1).arg(fullPayload.size()).toUtf8();
            }
            resp += "Connection: close\r\n\r\n";
            resp += slice;
            s->write(resp);
            s->disconnectFromHost();
        });
        connect(s, &QTcpSocket::disconnected, s, &QObject::deleteLater);
    });

    LocalFailoverProxy proxy;
    QVERIFY(proxy.start());
    const QString u1 = QStringLiteral("http://127.0.0.1:%1").arg(node1.serverPort());
    const QString u2 = QStringLiteral("http://127.0.0.1:%1").arg(node2.serverPort());
    proxy.setMirrorNodes({u1}, {u2}, {});

    const QString proxied = proxy.registerStream(u1 + QStringLiteral("/stream/tok123/test.mkv"));
    QNetworkAccessManager nam;
    QNetworkReply* reply = nam.get(QNetworkRequest{QUrl(proxied)});
    QSignalSpy spy(reply, &QNetworkReply::finished);
    QVERIFY(spy.wait(5000));
    QCOMPARE(reply->error(), QNetworkReply::NoError);
    const QByteArray got = reply->readAll();
    int firstDiff = -1;
    for (int i = 0; i < qMin(got.size(), fullPayload.size()); ++i) {
        if (got[i] != fullPayload[i]) { firstDiff = i; break; }
    }
    QVERIFY2(got == fullPayload, qPrintable(QStringLiteral("got=%1 want=%2 firstDiff=%3 node2Req=%4")
        .arg(got.size()).arg(fullPayload.size()).arg(firstDiff).arg(QString::fromLatin1(node2ReqRaw))));
    reply->deleteLater();
}

void AuroraCoreTests::thumbnailProviderHandlesConcurrentCancelAndAtomicCache() {
    QTemporaryDir tmp;
    QVERIFY(tmp.isValid());

    // Valid 1x1 gold RGBA PNG
    const QByteArray tinyPng = QByteArray::fromBase64(
        "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==");

    QTcpServer srv;
    QVERIFY(srv.listen(QHostAddress::LocalHost, 0));
    connect(&srv, &QTcpServer::newConnection, &srv, [&]() {
        QTcpSocket* s = srv.nextPendingConnection();
        auto* buf = new QByteArray();
        connect(s, &QTcpSocket::readyRead, s, [&, s, buf]() {
            buf->append(s->readAll());
            if (!buf->contains("\r\n\r\n")) return;
            const bool bad = buf->contains("/bad.png");
            delete buf;
            QTimer::singleShot(35, s, [s, bad, tinyPng]() {
                if (s->state() != QAbstractSocket::ConnectedState) {
                    s->deleteLater();
                    return;
                }
                const QByteArray body = bad ? QByteArray("<html>404</html>") : tinyPng;
                QByteArray resp = "HTTP/1.1 200 OK\r\nContent-Type: image/png\r\nContent-Length: " +
                                  QByteArray::number(body.size()) + "\r\nConnection: close\r\n\r\n" + body;
                s->write(resp);
                s->disconnectFromHost();
            });
        });
        connect(s, &QTcpSocket::disconnected, s, &QObject::deleteLater);
    });

    ThumbnailImageProvider provider(tmp.path());
    const QString goodBase = QStringLiteral("http://127.0.0.1:%1/logo").arg(srv.serverPort());
    QList<QQuickImageResponse*> kept;
    int finishedCount = 0;

    for (int i = 0; i < 16; ++i) {
        const QString u = (i == 15)
                              ? QStringLiteral("http://127.0.0.1:%1/bad.png").arg(srv.serverPort())
                              : QStringLiteral("%1_%2.png").arg(goodBase).arg(i % 4);
        QQuickImageResponse* r = provider.requestImageResponse(QString::fromUtf8(QUrl::toPercentEncoding(u)), QSize(64, 64));
        if (i % 2 == 1 && i < 14) {
            // Cancel and destroy half immediately mid-flight to verify cross-thread safety
            r->cancel();
            delete r;
        } else {
            connect(r, &QQuickImageResponse::finished, this, [&finishedCount]() { ++finishedCount; });
            kept.append(r);
        }
    }

    QTRY_COMPARE_WITH_TIMEOUT(finishedCount, kept.size(), 5000);
    for (int i = 0; i < kept.size() - 1; ++i) {
        QVERIFY2(kept[i]->errorString().isEmpty(), qPrintable(kept[i]->errorString()));
        auto* tf = kept[i]->textureFactory();
        QVERIFY(tf != nullptr);
        delete tf;
    }
    QVERIFY(!kept.last()->errorString().isEmpty()); // bad HTML rejected cleanly
    qDeleteAll(kept);

    // Ensure no leftover .tmp files remain in cache directory
    QDir cacheDir(tmp.path());
    QVERIFY(cacheDir.entryList({QStringLiteral("*.tmp.*")}, QDir::Files).isEmpty());
    QVERIFY(!cacheDir.entryList({QStringLiteral("*.img")}, QDir::Files).isEmpty());
}

void AuroraCoreTests::liveChannelSequenceDropsStaleResponse() {
    QTemporaryDir tmp;
    QVERIFY(tmp.isValid());

    QTcpServer srv;
    QVERIFY(srv.listen(QHostAddress::LocalHost, 0));
    connect(&srv, &QTcpServer::newConnection, &srv, [&]() {
        QTcpSocket* s = srv.nextPendingConnection();
        auto* buf = new QByteArray();
        connect(s, &QTcpSocket::readyRead, s, [&, s, buf]() {
            buf->append(s->readAll());
            if (!buf->contains("\r\n\r\n")) return;
            const bool isOld = buf->contains("category=old");
            delete buf;
            const int delayMs = isOld ? 220 : 10;
            QTimer::singleShot(delayMs, s, [s, isOld]() {
                if (s->state() != QAbstractSocket::ConnectedState) {
                    s->deleteLater();
                    return;
                }
                const QByteArray json = isOld
                    ? R"({"enabled":true,"total":1,"has_more":false,"items":[{"channel_id":"stale_old","name":"Stale"}]})"
                    : R"({"enabled":true,"total":1,"has_more":false,"items":[{"channel_id":"fresh_new","name":"Fresh"}]})";
                QByteArray resp = "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: " +
                                  QByteArray::number(json.size()) + "\r\nConnection: close\r\n\r\n" + json;
                s->write(resp);
                s->disconnectFromHost();
            });
        });
        connect(s, &QTcpSocket::disconnected, s, &QObject::deleteLater);
    });

    AppConfigStore cfg(tmp.path());
    cfg.setAuthToken(QStringLiteral("tok"));
    AuroraApiClient api(&cfg);
    api.setBaseUrlOverrideForTest(QStringLiteral("http://127.0.0.1:%1").arg(srv.serverPort()));

    QVariantList receivedBatches;
    connect(&api, &AuroraApiClient::liveChannelsReceived, this, [&](const QVariantList& items, int, int, bool, bool, const QString& err) {
        if (err.isEmpty()) receivedBatches.append(QVariant(items));
    });

    api.fetchLiveChannels(QStringLiteral("old"), QString(), QString(), false, true, 60, 0);
    api.fetchLiveChannels(QStringLiteral("new"), QString(), QString(), false, true, 60, 0);

    QTRY_VERIFY_WITH_TIMEOUT(receivedBatches.size() >= 1, 3000);
    QTest::qWait(350); // Allow the slower stale response to finish cleanly
    QCOMPARE(receivedBatches.size(), 1);
    const QVariantList freshItems = receivedBatches.first().toList();
    QCOMPARE(freshItems.size(), 1);
    QCOMPARE(freshItems.first().toMap().value(QStringLiteral("channel_id")).toString(), QStringLiteral("fresh_new"));
}

void AuroraCoreTests::profileSwitchDisablesAutoSelectUntilResumed() {
    QTemporaryDir tmp;
    QVERIFY(tmp.isValid());

    int profileReqCount = 0;
    QTcpServer srv;
    QVERIFY(srv.listen(QHostAddress::LocalHost, 0));
    connect(&srv, &QTcpServer::newConnection, &srv, [&]() {
        QTcpSocket* s = srv.nextPendingConnection();
        auto* buf = new QByteArray();
        connect(s, &QTcpSocket::readyRead, s, [&, s, buf]() {
            buf->append(s->readAll());
            if (!buf->contains("\r\n\r\n")) return;
            const QByteArray req = *buf;
            delete buf;
            QByteArray json = "{}";
            if (req.contains("/api/app/profiles")) {
                ++profileReqCount;
                json = R"({"profiles":[{"id":1,"name":"Owner","avatar_id":"gold_crown","has_pin":false,"is_kids":false,"is_default":true}],"can_change_password":true})";
            }
            const QByteArray resp = "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: " +
                                    QByteArray::number(json.size()) + "\r\nConnection: close\r\n\r\n" + json;
            s->write(resp);
            s->disconnectFromHost();
        });
        connect(s, &QTcpSocket::disconnected, s, &QObject::deleteLater);
    });

    AppConfigStore cfg(tmp.path());
    cfg.setAuthToken(QStringLiteral("tok_test"));
    AuroraApiClient api(&cfg);
    api.setBaseUrlOverrideForTest(QStringLiteral("http://127.0.0.1:%1").arg(srv.serverPort()));

    AppController ctrl(&cfg, &api, nullptr, nullptr, nullptr, nullptr);
    QSignalSpy profileSpy(&ctrl, &AppController::profilesDataChanged);

    // 1) Initial load auto-selects single unprotected profile
    ctrl.loadProfiles();
    QTRY_VERIFY_WITH_TIMEOUT(profileSpy.count() >= 1, 3000);
    QCOMPARE(ctrl.profileSelected(), true);
    QCOMPARE(cfg.activeProfileId(), 1);

    // 2) Manual switchProfileRequest must keep ProfilePickerPage open even after /api/profiles completes
    const int beforeReq = profileReqCount;
    ctrl.switchProfileRequest();
    QCOMPARE(ctrl.profileSelected(), false);
    QTRY_VERIFY_WITH_TIMEOUT(profileReqCount > beforeReq && profileSpy.count() >= 2, 3000);
    QTest::qWait(80);
    QCOMPARE(ctrl.profileSelected(), false);

    // 3) Returning via cancelProfileSwitch restores active profile cleanly
    ctrl.cancelProfileSwitch();
    QCOMPARE(ctrl.profileSelected(), true);
}

QTEST_MAIN(AuroraCoreTests)
