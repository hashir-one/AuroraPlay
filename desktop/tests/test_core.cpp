#include "AuroraCoreTests.hpp"

#include <QtTest>

#include <QTcpServer>
#include <QTcpSocket>
#include <QTemporaryDir>
#include <QTimer>
#include <QNetworkAccessManager>
#include <QNetworkReply>
#include <QImageReader>

#include "core/AppConfigStore.hpp"
#include "core/AppController.hpp"
#include "core/AuroraApiClient.hpp"
#include "core/DesktopUpdater.hpp"
#include "core/DownloadManager.hpp"
#include "core/LocalFailoverProxy.hpp"
#include "core/MusicController.hpp"
#include "core/RealtimeSyncClient.hpp"
#include "core/ThumbnailImageProvider.hpp"
#include "player/AudioSpectrumAnalyzer.hpp"
#include "player/MpvAudioPlayer.hpp"
#include "player/PlayerMath.hpp"
#include <cmath>
#include <vector>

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

    // 16x16 lossless WebP (RIFF....WEBPVP8L...) to verify Qt WebP plugin & WIC fallback on Windows
    const QByteArray tinyWebp = QByteArray::fromBase64("UklGRogAAABXRUJQVlA4THwAAAAvD8ADAFdgkG3k2CHU4IfwBtlGjh1CDX4Ib5Bt5Ngh1OCH8PMf294dAIAKVP5fBYxq26ryRoBTIlwacF8Dnw0M8I/g3BJWsKjyiRDRf7Vt2zDW5PS8gT8RJZnkJ9I0AZn2TARo57AoMF6v3JowOxGpqTRFSTmovL/8p4MI");
    qInfo("[Test] Qt supported image formats: %s", qPrintable(QString::fromUtf8(QImageReader::supportedImageFormats().join(','))));

    QTcpServer srv;
    QVERIFY(srv.listen(QHostAddress::LocalHost, 0));
    connect(&srv, &QTcpServer::newConnection, &srv, [&]() {
        QTcpSocket* s = srv.nextPendingConnection();
        auto* buf = new QByteArray();
        connect(s, &QTcpSocket::readyRead, s, [&, s, buf]() {
            buf->append(s->readAll());
            if (!buf->contains("\r\n\r\n")) return;
            const bool bad = buf->contains("/bad.png");
            const bool isWebp = buf->contains("/cover.webp");
            delete buf;
            QTimer::singleShot(35, s, [s, bad, isWebp, tinyPng, tinyWebp]() {
                if (s->state() != QAbstractSocket::ConnectedState) {
                    s->deleteLater();
                    return;
                }
                const QByteArray body = bad ? QByteArray("<html>404</html>") : (isWebp ? tinyWebp : tinyPng);
                const char* ctype = isWebp ? "image/webp" : "image/png";
                QByteArray resp = "HTTP/1.1 200 OK\r\nContent-Type: " + QByteArray(ctype) + "\r\nContent-Length: " +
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
        QString u = QStringLiteral("%1_%2.png").arg(goodBase).arg(i % 4);
        if (i == 14) u = QStringLiteral("http://127.0.0.1:%1/cover.webp").arg(srv.serverPort());
        if (i == 15) u = QStringLiteral("http://127.0.0.1:%1/bad.png").arg(srv.serverPort());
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

void AuroraCoreTests::catalogAndQuickSearchIsolationAndSequence() {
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
            const QByteArray req = *buf;
            delete buf;
            const bool isOldQuick = req.contains("q=old");
            const bool isFreshQuick = req.contains("q=fresh");
            const int delayMs = isOldQuick ? 220 : 10;
            QTimer::singleShot(delayMs, s, [s, isOldQuick, isFreshQuick]() {
                if (s->state() != QAbstractSocket::ConnectedState) {
                    s->deleteLater();
                    return;
                }
                QByteArray json = R"({"total":1,"items":[{"id":10,"title":"Catalog Movie","media_type":"movie"}]})";
                if (isOldQuick) {
                    json = R"({"total":1,"items":[{"id":20,"title":"Old Stale Search","media_type":"movie"}]})";
                } else if (isFreshQuick) {
                    json = R"({"total":2,"items":[{"id":30,"title":"Fresh Fast Result","media_type":"series"}]})";
                }
                const QByteArray resp = "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: " +
                                        QByteArray::number(json.size()) + "\r\nConnection: close\r\n\r\n" + json;
                s->write(resp);
                s->disconnectFromHost();
            });
        });
        connect(s, &QTcpSocket::disconnected, s, &QObject::deleteLater);
    });

    AppConfigStore cfg(tmp.path());
    cfg.setAuthToken(QStringLiteral("tok_test"));
    AuroraApiClient api(&cfg);
    api.setBaseUrlOverrideForTest(QStringLiteral("http://127.0.0.1:%1").arg(srv.serverPort()));

    AppController ctrl(&cfg, &api, nullptr, nullptr, nullptr, nullptr);
    QSignalSpy catSpy(&ctrl, &AppController::catalogDataChanged);
    QSignalSpy quickSpy(&ctrl, &AppController::quickSearchDataChanged);

    // 1) Load main CatalogPage dataset
    ctrl.searchCatalog(QString(), QStringLiteral("movie"), QString(), 60, 0, false);
    QTRY_VERIFY_WITH_TIMEOUT(catSpy.count() >= 1, 3000);
    QCOMPARE(ctrl.catalogItems().size(), 1);
    QCOMPARE(ctrl.catalogItems().first().toMap().value(QStringLiteral("title")).toString(), QStringLiteral("Catalog Movie"));

    // 2) Rapid typing in QuickSearch: "old" arrives late, "fresh" arrives fast
    ctrl.quickSearch(QStringLiteral("old"), 20);
    ctrl.quickSearch(QStringLiteral("fresh"), 20);
    QTRY_VERIFY_WITH_TIMEOUT(quickSpy.count() >= 1, 3000);
    QTest::qWait(320);

    QCOMPARE(ctrl.quickSearchItems().size(), 1);
    QCOMPARE(ctrl.quickSearchTotal(), 2);
    QCOMPARE(ctrl.quickSearchItems().first().toMap().value(QStringLiteral("title")).toString(), QStringLiteral("Fresh Fast Result"));

    // CatalogPage state must stay intact!
    QCOMPARE(ctrl.catalogItems().size(), 1);
    QCOMPARE(ctrl.catalogItems().first().toMap().value(QStringLiteral("title")).toString(), QStringLiteral("Catalog Movie"));

    // 3) Clearing QuickSearch clears quickSearchItems only
    ctrl.clearQuickSearch();
    QCOMPARE(ctrl.quickSearchItems().size(), 0);
    QCOMPARE(ctrl.quickSearchTotal(), 0);
    QCOMPARE(ctrl.catalogItems().size(), 1);
}

void AuroraCoreTests::titleDetailSequenceClearsStaleMetadata() {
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
            const QByteArray req = *buf;
            delete buf;
            const bool isSlow101 = req.contains("/api/app/title/101");
            const int delayMs = isSlow101 ? 220 : 10;
            QTimer::singleShot(delayMs, s, [s, isSlow101]() {
                if (s->state() != QAbstractSocket::ConnectedState) {
                    s->deleteLater();
                    return;
                }
                const QByteArray json = isSlow101
                    ? R"({"title":{"id":101,"title":"Slow Title 101"},"files":[],"seasons":[]})"
                    : R"({"title":{"id":202,"title":"Fast Title 202"},"files":[],"seasons":[]})";
                const QByteArray resp = "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: " +
                                        QByteArray::number(json.size()) + "\r\nConnection: close\r\n\r\n" + json;
                s->write(resp);
                s->disconnectFromHost();
            });
        });
        connect(s, &QTcpSocket::disconnected, s, &QObject::deleteLater);
    });

    AppConfigStore cfg(tmp.path());
    cfg.setAuthToken(QStringLiteral("tok_test"));
    AuroraApiClient api(&cfg);
    api.setBaseUrlOverrideForTest(QStringLiteral("http://127.0.0.1:%1").arg(srv.serverPort()));

    AppController ctrl(&cfg, &api, nullptr, nullptr, nullptr, nullptr);
    ctrl.openTitleDetail(101);
    ctrl.openTitleDetail(202);
    QTRY_COMPARE_WITH_TIMEOUT(ctrl.currentDetail().value(QStringLiteral("title")).toMap().value(QStringLiteral("id")).toLongLong(), qint64(202), 3000);
    QTest::qWait(320); // Let slow 101 complete cleanly — must not overwrite 202!
    QCOMPARE(ctrl.currentDetail().value(QStringLiteral("title")).toMap().value(QStringLiteral("id")).toLongLong(), qint64(202));
    QCOMPARE(ctrl.currentDetail().value(QStringLiteral("title")).toMap().value(QStringLiteral("title")).toString(), QStringLiteral("Fast Title 202"));

    // Opening another title immediately clears stale 202 payload while loading
    ctrl.openTitleDetail(101);
    QVERIFY(ctrl.currentDetail().isEmpty());
}

void AuroraCoreTests::thumbnailProviderMemoryLruServesInstantHits() {
    QTemporaryDir tmp;
    QVERIFY(tmp.isValid());

    const QByteArray tinyPng = QByteArray::fromBase64(
        "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==");

    int networkHits = 0;
    QTcpServer srv;
    QVERIFY(srv.listen(QHostAddress::LocalHost, 0));
    connect(&srv, &QTcpServer::newConnection, &srv, [&]() {
        QTcpSocket* s = srv.nextPendingConnection();
        auto* buf = new QByteArray();
        connect(s, &QTcpSocket::readyRead, s, [&, s, buf]() {
            buf->append(s->readAll());
            if (!buf->contains("\r\n\r\n")) return;
            ++networkHits;
            delete buf;
            QByteArray resp = "HTTP/1.1 200 OK\r\nContent-Type: image/png\r\nContent-Length: " +
                              QByteArray::number(tinyPng.size()) + "\r\nConnection: close\r\n\r\n" + tinyPng;
            s->write(resp);
            s->disconnectFromHost();
        });
        connect(s, &QTcpSocket::disconnected, s, &QObject::deleteLater);
    });

    ThumbnailImageProvider provider(tmp.path());
    const QString url = QStringLiteral("http://127.0.0.1:%1/poster.png").arg(srv.serverPort());
    const QString encoded = QString::fromUtf8(QUrl::toPercentEncoding(url));

    // 1) Initial fetch populates both memory LRU and disk cache
    QQuickImageResponse* r1 = provider.requestImageResponse(encoded, QSize(320, 480));
    QSignalSpy spy1(r1, &QQuickImageResponse::finished);
    QVERIFY(spy1.wait(3000));
    QVERIFY(r1->errorString().isEmpty());
    QCOMPARE(networkHits, 1);
    QCOMPARE(provider.memoryCacheCount(), 1);
    delete r1;

    // Remove disk file too, proving second request serves strictly from in-memory LRU!
    QDir cacheDir(tmp.path());
    for (const QString& f : cacheDir.entryList({QStringLiteral("*.img")}, QDir::Files)) {
        cacheDir.remove(f);
    }

    QQuickImageResponse* r2 = provider.requestImageResponse(encoded, QSize(320, 480));
    QSignalSpy spy2(r2, &QQuickImageResponse::finished);
    QVERIFY(spy2.wait(1000));
    QVERIFY(r2->errorString().isEmpty());
    auto* tf = r2->textureFactory();
    QVERIFY(tf != nullptr);
    delete tf;
    delete r2;
    QCOMPARE(networkHits, 1);

    provider.clearMemoryCache();
    QCOMPARE(provider.memoryCacheCount(), 0);
}

void AuroraCoreTests::playerCumulativeSeekAndBrightnessClamping() {
    // Rapid right arrow accumulation (+10s -> +20s -> +30s) even when currentPosSec lags behind
    const double s1 = PlayerMath::computeCumulativeSeekTarget(100.0, -1.0, -1, 10.0, 600.0);
    QCOMPARE(s1, 110.0);
    const double s2 = PlayerMath::computeCumulativeSeekTarget(100.5, s1, 120, 10.0, 600.0);
    QCOMPARE(s2, 120.0);
    const double s3 = PlayerMath::computeCumulativeSeekTarget(101.0, s2, 240, 10.0, 600.0);
    QCOMPARE(s3, 130.0);

    // Quick left undo steps cleanly backward from pending 130.0 -> 120.0
    const double undo = PlayerMath::computeCumulativeSeekTarget(101.0, s3, 300, -10.0, 600.0);
    QCOMPARE(undo, 120.0);

    // Expired tap window (>850ms) uses fresh settled currentPosSec
    const double fresh = PlayerMath::computeCumulativeSeekTarget(155.0, undo, 1200, -10.0, 600.0);
    QCOMPARE(fresh, 145.0);

    // Clamping at [0.0, duration]
    QCOMPARE(PlayerMath::computeCumulativeSeekTarget(4.0, -1.0, -1, -10.0, 600.0), 0.0);
    QCOMPARE(PlayerMath::computeCumulativeSeekTarget(595.0, -1.0, -1, 10.0, 600.0), 600.0);

    // Brightness clamping and mpv equalizer scale mapping
    QCOMPARE(PlayerMath::clampBrightnessPercent(-20.0), 10.0);
    QCOMPARE(PlayerMath::clampBrightnessPercent(250.0), 150.0);
    QCOMPARE(PlayerMath::mapBrightnessToMpv(100.0), 0.0);
    QCOMPARE(PlayerMath::mapBrightnessToMpv(10.0), -67.5);
    QCOMPARE(PlayerMath::mapBrightnessToMpv(150.0), 30.0);
}

void AuroraCoreTests::configStoreVolumeDebounceDoesNotDropFinalValue() {
    QTemporaryDir tmp;
    QVERIFY(tmp.isValid());
    {
        AppConfigStore store(tmp.path());
        store.setAuthToken(QStringLiteral("tok_persist"));
        QVERIFY(QFile::exists(store.configPath()));
        for (int i = 0; i < 40; ++i) {
            store.setVolume(50.0 + i);
        }
        store.setVolume(122.5);
        // Before debounce timer fires, file on disk has not yet been spammed 41 times; destructor flushes 122.5 cleanly
    }
    AppConfigStore reloaded(tmp.path());
    QVERIFY(qAbs(reloaded.volume() - 122.5) < 0.01);
}

void AuroraCoreTests::downloadManagerOffThreadSegmentPlanAndState() {
    QTemporaryDir tmp;
    QVERIFY(tmp.isValid());

    const QByteArray payload(128 * 1024, 'A');
    QTcpServer srv;
    QVERIFY(srv.listen(QHostAddress::LocalHost, 0));
    connect(&srv, &QTcpServer::newConnection, &srv, [&srv, payload]() {
        QTcpSocket* sock = srv.nextPendingConnection();
        if (!sock) return;
        auto* buf = new QByteArray();
        connect(sock, &QTcpSocket::readyRead, sock, [sock, buf, payload]() {
            buf->append(sock->readAll());
            if (!buf->contains("\r\n\r\n")) return;
            const QByteArray req = *buf;
            delete buf;
            if (req.contains("Range: bytes=0-0")) {
                QByteArray h = "HTTP/1.1 206 Partial Content\r\nContent-Range: bytes 0-0/" +
                               QByteArray::number(payload.size()) + "\r\nContent-Length: 1\r\nConnection: close\r\n\r\n";
                sock->write(h + payload.left(1));
            } else {
                QByteArray h = "HTTP/1.1 206 Partial Content\r\nContent-Range: bytes 0-" +
                               QByteArray::number(payload.size() - 1) + "/" +
                               QByteArray::number(payload.size()) + "\r\nContent-Length: " +
                               QByteArray::number(payload.size()) + "\r\nConnection: close\r\n\r\n";
                sock->write(h + payload);
            }
            sock->disconnectFromHost();
        });
        connect(sock, &QTcpSocket::disconnected, sock, &QObject::deleteLater);
    });

    AppConfigStore cfg(tmp.path());
    cfg.setDownloadDir(tmp.path() + QStringLiteral("/dl"));
    LocalFailoverProxy proxy;
    DownloadManager dm(&cfg, &proxy);
    QSignalSpy doneSpy(&dm, &DownloadManager::downloadCompleted);

    const QString url = QStringLiteral("http://127.0.0.1:%1/sample.mkv").arg(srv.serverPort());
    const QString taskId = dm.enqueue(42, 7, QStringLiteral("Sample Movie"), QStringLiteral("sample.mkv"),
                                      QStringLiteral("1080p"), QString(), url);
    QVERIFY(!taskId.isEmpty());
    QVERIFY(doneSpy.wait(5000));
    QCOMPARE(dm.completedCount(), 1);
    const QString savedPath = dm.completedPathForTitle(42, 7);
    QVERIFY(!savedPath.isEmpty());
    QFile outF(savedPath);
    QVERIFY(outF.open(QIODevice::ReadOnly));
    QCOMPARE(outF.size(), payload.size());
    outF.close();

    dm.cancelAndDelete(taskId);
    QTRY_VERIFY(!QFile::exists(savedPath));
}

void AuroraCoreTests::serverInfoUpdatesMusicAvailabilityAndController() {
    QTemporaryDir tmp;
    QVERIFY(tmp.isValid());

    AppConfigStore cfg(tmp.path());
    AuroraApiClient api(&cfg);
    LocalFailoverProxy proxy;
    DownloadManager dm(&cfg, &proxy);
    VlcLauncher vlc;
    DesktopUpdater updater(&cfg);
    AppController app(&cfg, &api, &proxy, &dm, &vlc, &updater);

    QCOMPARE(app.musicEnabled(), true);
    QVERIFY(app.music() != nullptr);
    QVERIFY(app.music()->eqPresetNames().contains(QStringLiteral("Bass Boost")));

    app.applyServerInfo({
        {QStringLiteral("music_enabled"), false},
        {QStringLiteral("desktop_version"), QStringLiteral("1.1.0")}
    });
    QCOMPARE(app.musicEnabled(), false);

    app.applyServerInfo({
        {QStringLiteral("music_enabled"), true}
    });
    QCOMPARE(app.musicEnabled(), true);
    QCOMPARE(DesktopUpdater::compareVersions(QStringLiteral("1.0.3"), QStringLiteral("1.1.0")), -1);
}

void AuroraCoreTests::desktopUpdaterPrefersMsiAndDetectsHeaders() {
    QCOMPARE(DesktopUpdater::detectInstallerKind(QByteArray("\xD0\xCF\x11\xE0\xA1\xB1\x1A\xE1", 8)), QStringLiteral("msi"));
    QCOMPARE(DesktopUpdater::detectInstallerKind(QByteArray("MZ\x90\x00", 4)), QStringLiteral("exe"));
    QCOMPARE(DesktopUpdater::detectInstallerKind(QByteArray("PK\x03\x04", 4)), QString());

    QTemporaryDir tmp;
    QVERIFY(tmp.isValid());
    AppConfigStore cfg(tmp.path());
    DesktopUpdater updater(&cfg);

    updater.applyFromAppInfo({
        {QStringLiteral("desktop_version"), QStringLiteral("9.9.9")},
        {QStringLiteral("desktop_download_url"), QStringLiteral("/download/auroraplay-setup.exe")},
        {QStringLiteral("desktop_msi_url"), QStringLiteral("/download/auroraplay-setup.msi")},
        {QStringLiteral("desktop_msi_size"), 4096},
        {QStringLiteral("desktop_release_notes"), QStringLiteral("Signed MSI release")}
    });
    QCOMPARE(updater.updateAvailable(), true);
    QCOMPARE(updater.downloadUrl(), QStringLiteral("https://oracle.hxdev.in/download/auroraplay-setup.msi"));

    updater.applyFromAppInfo({
        {QStringLiteral("desktop_version"), QStringLiteral("9.9.9")},
        {QStringLiteral("desktop_download_url"), QStringLiteral("/download/auroraplay-setup.exe")}
    });
    QCOMPARE(updater.downloadUrl(), QStringLiteral("https://oracle.hxdev.in/download/auroraplay-setup.exe"));
}

void AuroraCoreTests::musicEqualizerFilterAndLrcParser() {
    // Bypassed when disabled or flat zero gains
    QCOMPARE(MpvAudioPlayer::buildEqualizerFilter(false, {6, 5, 4, 0, 0, 0, 0, 0, 0, 0}), QString());
    QCOMPARE(MpvAudioPlayer::buildEqualizerFilter(true, {0, 0, 0, 0, 0, 0, 0, 0, 0, 0}), QString());

    // Clamps gains to [-12, +12] and omits zero bands
    const QString lavfi = MpvAudioPlayer::buildEqualizerFilter(true, {20.0, 0.0, -18.0, 2.5, 0, 0, 0, 0, 0, 0});
    QVERIFY(lavfi.startsWith(QStringLiteral("lavfi=[")));
    QVERIFY(lavfi.contains(QStringLiteral("equalizer=f=32:width_type=o:width=1.0:g=12.0")));
    QVERIFY(lavfi.contains(QStringLiteral("equalizer=f=125:width_type=o:width=1.0:g=-12.0")));
    QVERIFY(!lavfi.contains(QStringLiteral("f=64:")));

    // Aurora Deep Bass builds headroom preamp, lowshelf, 10-band curve, and soft alimiter
    const QList<double> deepCurve = MusicController::presetGains(QStringLiteral("Aurora Deep Bass"));
    QCOMPARE(deepCurve, (QList<double>{6, 5, 3, 1, 0, -1, 1, 2, 3, 2}));
    const QString deepLavfi = MpvAudioPlayer::buildAudioFilter(true, deepCurve, true);
    QVERIFY(deepLavfi.contains(QStringLiteral("volume=-2.0dB")));
    QVERIFY(deepLavfi.contains(QStringLiteral("lowshelf=f=50")));
    QVERIFY(deepLavfi.contains(QStringLiteral("alimiter=limit=0.94")));
    QCOMPARE(MpvAudioPlayer::buildAudioFilter(false, deepCurve, true), QString());

    // Live libmpv validation: ensure bundled libmpv FFmpeg graph compiles & plays Deep Bass filter cleanly
    {
        QTemporaryDir wavTmp;
        QVERIFY(wavTmp.isValid());
        const QString wavPath = wavTmp.filePath(QStringLiteral("silence.wav"));
        QFile wf(wavPath);
        QVERIFY(wf.open(QIODevice::WriteOnly));
        const int sampleRate = 44100;
        const int numSamples = sampleRate / 4; // 250ms stereo 16-bit PCM
        const quint32 dataBytes = static_cast<quint32>(numSamples * 4);
        const quint32 chunkSize = 36 + dataBytes;
        QByteArray hdr;
        hdr.append("RIFF", 4);
        hdr.append(reinterpret_cast<const char*>(&chunkSize), 4);
        hdr.append("WAVEfmt ", 8);
        const quint32 sub1 = 16; const quint16 fmt = 1; const quint16 ch = 2;
        const quint32 sr = sampleRate; const quint32 br = sampleRate * 4;
        const quint16 align = 4; const quint16 bps = 16;
        hdr.append(reinterpret_cast<const char*>(&sub1), 4);
        hdr.append(reinterpret_cast<const char*>(&fmt), 2);
        hdr.append(reinterpret_cast<const char*>(&ch), 2);
        hdr.append(reinterpret_cast<const char*>(&sr), 4);
        hdr.append(reinterpret_cast<const char*>(&br), 4);
        hdr.append(reinterpret_cast<const char*>(&align), 2);
        hdr.append(reinterpret_cast<const char*>(&bps), 2);
        hdr.append("data", 4);
        hdr.append(reinterpret_cast<const char*>(&dataBytes), 4);
        wf.write(hdr);
        wf.write(QByteArray(static_cast<int>(dataBytes), '\0'));
        wf.close();

        MpvAudioPlayer mpv;
        QVERIFY(mpv.ensureEngine());
        QString playErr;
        bool endedCleanly = false;
        connect(&mpv, &MpvAudioPlayer::trackEnded, &mpv, [&](bool eof, const QString& err) {
            if (eof) endedCleanly = true;
            else if (!err.isEmpty()) playErr = err;
        });
        mpv.setEqualizer(true, deepCurve, true);
        mpv.loadAndPlay(wavPath, 0.0, false);
        QTRY_VERIFY_WITH_TIMEOUT(endedCleanly || !playErr.isEmpty(), 4000);
        QVERIFY2(playErr.isEmpty(), qPrintable(playErr));
        QVERIFY(endedCleanly);
    }

    // LRC parser handles multi-tag cues and chronological sorting
    const QString lrc = QStringLiteral("[ar:Test]\n[00:25.00] Chorus Line\n[00:05.50][00:40.250] Hook Line\n");
    const QVariantList parsed = MusicController::parseSyncedLyrics(lrc);
    QCOMPARE(parsed.size(), 3);
    QCOMPARE(parsed.at(0).toMap().value(QStringLiteral("time_ms")).toLongLong(), qint64(5500));
    QCOMPARE(parsed.at(0).toMap().value(QStringLiteral("text")).toString(), QStringLiteral("Hook Line"));
    QCOMPARE(parsed.at(1).toMap().value(QStringLiteral("time_ms")).toLongLong(), qint64(25000));
    QCOMPARE(parsed.at(2).toMap().value(QStringLiteral("time_ms")).toLongLong(), qint64(40250));

    QCOMPARE(MusicController::findActiveLyricIndex(parsed, 1000), -1);
    QCOMPARE(MusicController::findActiveLyricIndex(parsed, 5600), 0);
    QCOMPARE(MusicController::findActiveLyricIndex(parsed, 26000), 1);
    QCOMPARE(MusicController::findActiveLyricIndex(parsed, 50000), 2);
}

void AuroraCoreTests::musicControllerPersistenceAndFailover() {
    QTemporaryDir tmp;
    QVERIFY(tmp.isValid());

    QByteArray lastNowPlayingBody;
    QTcpServer srv;
    QVERIFY(srv.listen(QHostAddress::LocalHost, 0));
    connect(&srv, &QTcpServer::newConnection, &srv, [&]() {
        QTcpSocket* s = srv.nextPendingConnection();
        auto* buf = new QByteArray();
        connect(s, &QTcpSocket::readyRead, s, [&, s, buf]() {
            buf->append(s->readAll());
            const int hdrEnd = buf->indexOf("\r\n\r\n");
            if (hdrEnd < 0) return;
            const QByteArray hdr = buf->left(hdrEnd);
            int contentLen = 0;
            for (const QByteArray& line : hdr.split('\n')) {
                if (line.toLower().startsWith("content-length:")) {
                    contentLen = line.mid(15).trimmed().toInt();
                }
            }
            if (buf->size() < hdrEnd + 4 + contentLen) return;
            const QByteArray req = *buf;
            delete buf;

            QByteArray json = R"({"ok":true,"data":{}})";
            if (req.contains("POST /api/music/library/now-playing")) {
                lastNowPlayingBody = req.mid(hdrEnd + 4);
                json = R"({"ok":true,"data":{"saved":true}})";
            } else if (req.contains("GET /api/music/home")) {
                json = R"({"ok":true,"data":{"greeting":"Good Evening","trending":[],"daily_mixes":[]}})";
            } else if (req.contains("GET /api/music/library/now-playing")) {
                json = R"({"ok":true,"data":{"song_id":"song_srv","position_sec":42,"updated_at":"2026-12-17T08:00:00Z","song":{"id":"song_srv","name":"Server Track","duration":210,"artists":{"primary":[{"id":"art1","name":"Artist One"}]}}}})";
            } else if (req.contains("GET /api/music/library/likes")) {
                json = R"({"ok":true,"data":[]})";
            } else if (req.contains("GET /api/music/library/playlists")) {
                json = R"({"ok":true,"data":[]})";
            }
            const QByteArray resp = "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: " +
                                    QByteArray::number(json.size()) + "\r\nConnection: close\r\n\r\n" + json;
            s->write(resp);
            s->disconnectFromHost();
        });
        connect(s, &QTcpSocket::disconnected, s, &QObject::deleteLater);
    });

    {
        AppConfigStore cfg(tmp.path());
        cfg.setAuthToken(QStringLiteral("tok_music"));
        AuroraApiClient api(&cfg);
        api.setBaseUrlOverrideForTest(QStringLiteral("http://127.0.0.1:%1").arg(srv.serverPort()));

        MusicController mc(&cfg, &api);
        QCOMPARE(mc.eqBands().size(), 10);
        for (int b = 0; b < 10; ++b) {
            QCOMPARE(mc.eqBands().at(b).toDouble(), 0.0);
        }
        mc.handleSessionState(true, QStringLiteral("hashir"), 1);
        mc.setEqEnabled(true);
        mc.applyEqPreset(QStringLiteral("Vocal"));
        mc.setSpeed(1.25);

        QTRY_VERIFY_WITH_TIMEOUT(mc.hasTrack(), 3000);
        QCOMPARE(mc.currentSongId(), QStringLiteral("song_srv"));
        QCOMPARE(mc.currentTrack().value(QStringLiteral("name")).toString(), QStringLiteral("Server Track"));
        QCOMPARE(mc.currentTrack().value(QStringLiteral("artist")).toString(), QStringLiteral("Artist One"));
        QCOMPARE(mc.hasSavedResume(), true);
        QCOMPARE(qRound(mc.position()), 42);
    }

    // Reconstruct controller and verify EQ prefs + local resume file survived restart cleanly
    AppConfigStore cfg2(tmp.path());
    AuroraApiClient api2(&cfg2);
    MusicController mc2(&cfg2, &api2);
    QCOMPARE(mc2.eqEnabled(), true);
    QCOMPARE(mc2.eqPreset(), QStringLiteral("Vocal"));
    QCOMPARE(mc2.speed(), 1.25);
    mc2.handleSessionState(true, QStringLiteral("hashir"), 1);
    QCOMPARE(mc2.hasTrack(), true);
    QCOMPARE(mc2.currentSongId(), QStringLiteral("song_srv"));
}

void AuroraCoreTests::musicSearchRadioAndOnboarding() {
    QTemporaryDir tmp;
    QVERIFY(tmp.isValid());

    QByteArray lastRadioQuery;
    bool onboardingSaved = false;
    QTcpServer srv;
    QVERIFY(srv.listen(QHostAddress::LocalHost, 0));
    connect(&srv, &QTcpServer::newConnection, &srv, [&]() {
        QTcpSocket* s = srv.nextPendingConnection();
        auto* buf = new QByteArray();
        connect(s, &QTcpSocket::readyRead, s, [&, s, buf]() {
            buf->append(s->readAll());
            const int hdrEnd = buf->indexOf("\r\n\r\n");
            if (hdrEnd < 0) return;
            const QByteArray hdr = buf->left(hdrEnd);
            int contentLen = 0;
            for (const QByteArray& line : hdr.split('\n')) {
                if (line.toLower().startsWith("content-length:")) {
                    contentLen = line.mid(15).trimmed().toInt();
                }
            }
            if (buf->size() < hdrEnd + 4 + contentLen) return;
            const QByteArray req = *buf;
            delete buf;

            QByteArray json = R"({"ok":true,"data":{}})";
            if (req.contains("GET /api/music/home")) {
                json = onboardingSaved
                    ? R"({"ok":true,"data":{"greeting":"Hi","needs_onboarding":false,"trending":[],"daily_mixes":[]}})"
                    : R"({"ok":true,"data":{"greeting":"Hi","needs_onboarding":true,"trending":[],"daily_mixes":[]}})";
            } else if (req.contains("GET /api/music/radio/next")) {
                const int lineEnd = req.indexOf("\r\n");
                lastRadioQuery = req.left(lineEnd);
                json = R"({"ok":true,"data":[{"id":"rad_1","name":"Apna Bana Le","duration":210,"reason":"Matches your taste","artists":{"primary":[{"id":"ar1","name":"Arijit Singh"}]}}]})";
            } else if (req.contains("GET /api/music/onboarding/catalog")) {
                json = R"({"ok":true,"data":{"languages":["Hindi","Malayalam"],"artists":[{"id":"ar_sushin","name":"Sushin Shyam","image_url":"","reason":"Similar to Fahadh"}]}})";
            } else if (req.contains("GET /api/music/onboarding")) {
                json = onboardingSaved
                    ? R"({"ok":true,"data":{"completed":true,"languages":["Malayalam"],"artists":[{"id":"ar_sushin","name":"Sushin Shyam"}]}})"
                    : R"({"ok":true,"data":{"completed":false,"languages":["Malayalam"],"artists":[]}})";
            } else if (req.contains("POST /api/music/onboarding")) {
                onboardingSaved = true;
                json = R"({"ok":true,"data":{"saved":true}})";
            } else if (req.contains("GET /api/music/library/likes") || req.contains("GET /api/music/library/playlists")) {
                json = R"({"ok":true,"data":[]})";
            }
            const QByteArray resp = "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: " +
                                    QByteArray::number(json.size()) + "\r\nConnection: close\r\n\r\n" + json;
            s->write(resp);
            s->disconnectFromHost();
        });
        connect(s, &QTcpSocket::disconnected, s, &QObject::deleteLater);
    });

    AppConfigStore cfg(tmp.path());
    cfg.setAuthToken(QStringLiteral("tok_onb"));
    AuroraApiClient api(&cfg);
    api.setBaseUrlOverrideForTest(QStringLiteral("http://127.0.0.1:%1").arg(srv.serverPort()));

    MusicController mc(&cfg, &api);
    mc.handleSessionState(true, QStringLiteral("hashir"), 1);
    QTRY_VERIFY_WITH_TIMEOUT(mc.needsOnboarding(), 3000);

    // Search play seeds single track + fetches mode=search radio + preserves reason
    mc.playSearchSong({
        {QStringLiteral("id"), QStringLiteral("seed_k")},
        {QStringLiteral("name"), QStringLiteral("Kesariya")},
        {QStringLiteral("artist"), QStringLiteral("Arijit Singh")}
    }, QStringLiteral("Kesariya"));

    QTRY_COMPARE_WITH_TIMEOUT(mc.queue().size(), 2, 3000);
    QVERIFY(lastRadioQuery.contains("mode=search"));
    QVERIFY(lastRadioQuery.contains("exclude_ids=seed_k"));
    QCOMPARE(mc.queue().at(1).toMap().value(QStringLiteral("reason")).toString(), QStringLiteral("Matches your taste"));
    QVERIFY(mc.playContextLabel().contains(QStringLiteral("Taste Radio")));

    // Onboarding catalog + save clears needsOnboarding
    mc.openOnboardingDialog(true);
    QTRY_VERIFY_WITH_TIMEOUT(!mc.onboardingCatalog().isEmpty(), 3000);
    mc.submitOnboarding({QStringLiteral("Malayalam")}, {
        QVariantMap{{QStringLiteral("id"), QStringLiteral("ar_sushin")}, {QStringLiteral("name"), QStringLiteral("Sushin Shyam")}}
    }, false);
    QTRY_VERIFY_WITH_TIMEOUT(!mc.needsOnboarding(), 3000);

    mc.setAutoplayRadio(false);
    QCOMPARE(mc.autoplayRadio(), false);

    // Deep Bass toggle snapshots & restores prior preset, plus mute & 5m/45m sleep presets
    mc.applyEqPreset(QStringLiteral("Vocal"));
    mc.setEqEnabled(true);
    QCOMPARE(mc.deepBassActive(), false);
    mc.toggleDeepBass();
    QCOMPARE(mc.deepBassActive(), true);
    QCOMPARE(mc.eqPreset(), QStringLiteral("Aurora Deep Bass"));
    mc.toggleDeepBass();
    QCOMPARE(mc.deepBassActive(), false);
    QCOMPARE(mc.eqPreset(), QStringLiteral("Vocal"));
    QCOMPARE(mc.eqEnabled(), true);

    mc.setVolume(72.0);
    mc.toggleMute();
    QCOMPARE(qRound(mc.volume()), 0);
    mc.toggleMute();
    QCOMPARE(qRound(mc.volume()), 72);

    mc.setSleepTimer(QStringLiteral("5m"));
    QCOMPARE(mc.sleepRemainingSec(), 300);
    mc.setSleepTimer(QStringLiteral("45m"));
    QCOMPARE(mc.sleepRemainingSec(), 2700);
    mc.setSleepTimer(QStringLiteral("off"));
}

void AuroraCoreTests::audioSpectrumFftAndBandIsolation() {
    constexpr int kFs = 48000;
    constexpr int kN = AudioSpectrumAnalyzer::kFftSize;
    constexpr double kTwoPi = 6.28318530717958647692;

    std::vector<double> bands10(AudioSpectrumAnalyzer::kBandCount10, AudioSpectrumAnalyzer::kFloorLevel);
    std::vector<double> bars36(AudioSpectrumAnalyzer::kBarCount36, AudioSpectrumAnalyzer::kFloorLevel);

    // 1. 100 Hz bass sine wave (plus intentional DC offset +0.25 which must be removed by mean subtraction)
    std::vector<float> bassPcm(kN, 0.0f);
    for (int i = 0; i < kN; ++i) {
        bassPcm[i] = static_cast<float>(0.25 + 0.35 * std::sin(kTwoPi * 100.0 * i / kFs));
    }
    for (int step = 0; step < 5; ++step) {
        AudioSpectrumAnalyzer::computeSpectrumFromPcm(bassPcm.data(), kN, kFs, bands10, bars36);
    }
    QCOMPARE(static_cast<int>(bands10.size()), 10);
    QCOMPARE(static_cast<int>(bars36.size()), 36);
    // 100 Hz sits inside ISO Band 2 (88..177 Hz, center 125 Hz)
    QVERIFY2(bands10[2] > 0.60, qPrintable(QStringLiteral("Expected 125Hz band peak, got %1").arg(bands10[2])));
    QVERIFY(bands10[2] > bands10[7]); // much stronger than 4kHz
    QVERIFY(bands10[8] <= 0.14);
    QVERIFY(bands10[9] <= 0.14);
    QVERIFY2(bars36[2] > 0.65, qPrintable(QStringLiteral("Expected 100Hz 36-bar peak at index 2, got %1").arg(bars36[2])));
    QVERIFY(bars36[2] > bars36[18]);
    QVERIFY(bars36[32] <= 0.14);

    // 2. 4000 Hz tone -> peaks cleanly in ISO Band 7 (2828..5657 Hz, center 4K) while bass decays
    std::vector<float> highPcm(kN, 0.0f);
    for (int i = 0; i < kN; ++i) {
        highPcm[i] = static_cast<float>(0.35 * std::sin(kTwoPi * 4000.0 * i / kFs));
    }
    for (int step = 0; step < 8; ++step) {
        AudioSpectrumAnalyzer::computeSpectrumFromPcm(highPcm.data(), kN, kFs, bands10, bars36);
    }
    QVERIFY2(bands10[7] > 0.65, qPrintable(QStringLiteral("Expected 4K band peak, got %1").arg(bands10[7])));
    QVERIFY(bands10[7] > bands10[2]);
    QVERIFY2(bars36[18] > 0.65, qPrintable(QStringLiteral("Expected 4kHz 36-bar peak at index 18, got %1").arg(bars36[18])));
    QVERIFY(bars36[18] > bars36[2]);

    // 3. Silence settles smoothly back down to rest floor without NaNs
    std::vector<float> silentPcm(kN, 0.0f);
    for (int step = 0; step < 20; ++step) {
        AudioSpectrumAnalyzer::computeSpectrumFromPcm(silentPcm.data(), kN, kFs, bands10, bars36);
    }
    for (double v : bands10) {
        QVERIFY(!std::isnan(v));
        QVERIFY(v >= AudioSpectrumAnalyzer::kFloorLevel && v <= 0.10);
    }
    for (double v : bars36) {
        QVERIFY(!std::isnan(v));
        QVERIFY(v >= AudioSpectrumAnalyzer::kFloorLevel && v <= 0.10);
    }

    // 4. MusicController initializes 10-band and 36-bar spectrum properties cleanly
    QTemporaryDir tmp;
    QVERIFY(tmp.isValid());
    AppConfigStore cfg(tmp.path());
    AuroraApiClient api(&cfg);
    MusicController mc(&cfg, &api);
    QCOMPARE(mc.spectrumBands10().size(), 10);
    QCOMPARE(mc.spectrumBars36().size(), 36);

    // 5. Live Windows WASAPI Loopback worker starts, captures/idles cleanly, and joins without deadlock
    AudioSpectrumAnalyzer liveAnalyzer;
    QCOMPARE(liveAnalyzer.active(), false);
    liveAnalyzer.setActive(true);
    QCOMPARE(liveAnalyzer.active(), true);
    QTest::qWait(80);
    liveAnalyzer.setActive(false);
    QCOMPARE(liveAnalyzer.active(), false);
    QCOMPARE(liveAnalyzer.bands10().size(), 10);
    QCOMPARE(liveAnalyzer.bars36().size(), 36);
}

void AuroraCoreTests::proxyPrefetchRamHitAnd416RangeHandling() {
    QByteArray fullBody = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789";
    int upstreamHitCount = 0;

    QTcpServer srv;
    QVERIFY(srv.listen(QHostAddress::LocalHost, 0));
    connect(&srv, &QTcpServer::newConnection, &srv, [&]() {
        QTcpSocket* s = srv.nextPendingConnection();
        auto* buf = new QByteArray();
        connect(s, &QTcpSocket::readyRead, s, [&, s, buf]() {
            buf->append(s->readAll());
            if (!buf->contains("\r\n\r\n")) return;
            ++upstreamHitCount;
            const QString reqStr = QString::fromUtf8(*buf);
            delete buf;

            qint64 start = 0;
            qint64 end = fullBody.size() - 1;
            bool hasEnd = false;
            for (const QString& line : reqStr.split("\r\n")) {
                if (line.startsWith(QStringLiteral("Range:"), Qt::CaseInsensitive)) {
                    LocalFailoverProxy::parseHttpRange(line.mid(6).trimmed(), &start, &end, &hasEnd);
                }
            }
            if (start >= fullBody.size()) {
                s->write("HTTP/1.1 416 Range Not Satisfiable\r\nContent-Range: bytes */" +
                         QByteArray::number(fullBody.size()) + "\r\nConnection: close\r\n\r\n");
                s->disconnectFromHost();
                return;
            }
            if (!hasEnd || end >= fullBody.size()) end = fullBody.size() - 1;
            const QByteArray chunk = fullBody.mid(static_cast<int>(start), static_cast<int>(end - start + 1));
            QByteArray hdr = "HTTP/1.1 206 Partial Content\r\nAccept-Ranges: bytes\r\nContent-Type: video/mp4\r\n";
            hdr += "Content-Range: bytes " + QByteArray::number(start) + "-" + QByteArray::number(end) + "/" +
                   QByteArray::number(fullBody.size()) + "\r\n";
            hdr += "Content-Length: " + QByteArray::number(chunk.size()) + "\r\nConnection: close\r\n\r\n";
            s->write(hdr + chunk);
            s->disconnectFromHost();
        });
        connect(s, &QTcpSocket::disconnected, s, &QObject::deleteLater);
    });

    LocalFailoverProxy proxy;
    QVERIFY(proxy.start());
    const QString mirrorRoot = QStringLiteral("http://127.0.0.1:%1").arg(srv.serverPort());
    proxy.setMirrorNodes({mirrorRoot}, {}, {});
    const QString proxyUrl = proxy.registerStream(mirrorRoot + QStringLiteral("/stream/99?token=t"), {}, QStringLiteral("clip.mp4"));

    // 1. Pre-warm bytes [0, ...) into LocalFailoverProxy RAM cache
    proxy.prefetchStream(proxyUrl, 65536);
    QTRY_COMPARE_WITH_TIMEOUT(upstreamHitCount, 1, 3000);
    QTest::qWait(50);

    // 2. Request sub-range [4, 15] -> must serve 206 from RAM with zero additional upstream fetches
    QTcpSocket client1;
    client1.connectToHost(QHostAddress::LocalHost, static_cast<quint16>(proxy.port()));
    QVERIFY(client1.waitForConnected(2000));
    const QByteArray path1 = QUrl(proxyUrl).path(QUrl::FullyEncoded).toUtf8();
    client1.write("GET " + path1 + " HTTP/1.1\r\nHost: 127.0.0.1\r\nRange: bytes=4-15\r\nConnection: close\r\n\r\n");
    QTRY_VERIFY_WITH_TIMEOUT(client1.state() == QAbstractSocket::UnconnectedState, 3000);
    const QByteArray raw1 = client1.readAll();
    QVERIFY(raw1.startsWith("HTTP/1.1 206 Partial Content"));
    QCOMPARE(raw1.mid(raw1.indexOf("\r\n\r\n") + 4), fullBody.mid(4, 12));
    QCOMPARE(upstreamHitCount, 1);

    // 3. Request past EOF -> must return 416 Range Not Satisfiable (not 502)
    QTcpSocket client2;
    client2.connectToHost(QHostAddress::LocalHost, static_cast<quint16>(proxy.port()));
    QVERIFY(client2.waitForConnected(2000));
    client2.write("GET " + path1 + " HTTP/1.1\r\nHost: 127.0.0.1\r\nRange: bytes=9999-\r\nConnection: close\r\n\r\n");
    QTRY_VERIFY_WITH_TIMEOUT(client2.state() == QAbstractSocket::UnconnectedState, 3000);
    const QByteArray raw2 = client2.readAll();
    QVERIFY(raw2.startsWith("HTTP/1.1 416 Range Not Satisfiable"));
}

void AuroraCoreTests::realtimeSseParserAndTrackPrefsAndHandoff() {
    // 1. SSE multi-frame & CRLF framing
    QByteArray sseBuf =
        "event: state\r\ndata: {\"type\":\"state\",\"room\":{\"code\":\"ABC123\"}}\r\n\r\n"
        ": keepalive\r\n\r\n"
        "event: chat\ndata: {\"type\":\"chat\",\"message\":\"hi\"}\n";
    const QList<QByteArray> firstPass = RealtimeSyncClient::extractSsePayloads(&sseBuf);
    QCOMPARE(firstPass.size(), 1);
    QVERIFY(firstPass.first().contains("ABC123"));
    sseBuf.append("\n");
    const QList<QByteArray> secondPass = RealtimeSyncClient::extractSsePayloads(&sseBuf);
    QCOMPARE(secondPass.size(), 1);
    QVERIFY(secondPass.first().contains("\"chat\""));

    // 2. AppConfigStore persists audio & subtitle track language preferences
    QTemporaryDir tmp;
    QVERIFY(tmp.isValid());
    {
        AppConfigStore cfg(tmp.path());
        cfg.setPrefAudioLang(QStringLiteral("JA"));
        cfg.setPrefSubtitleLang(QStringLiteral("EN"));
    }
    AppConfigStore reloaded(tmp.path());
    QCOMPARE(reloaded.prefAudioLang(), QStringLiteral("ja"));
    QCOMPARE(reloaded.prefSubtitleLang(), QStringLiteral("en"));
}

QTEST_MAIN(AuroraCoreTests)
