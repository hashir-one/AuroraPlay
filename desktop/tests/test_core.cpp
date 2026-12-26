#include "AuroraCoreTests.hpp"

#include <QtTest>

#include <QTcpServer>
#include <QTcpSocket>
#include <QTemporaryDir>
#include <QTimer>
#include <QNetworkAccessManager>
#include <QNetworkReply>
#include <QImageReader>
#include <QCryptographicHash>
#include <QUrlQuery>
#include <QQmlComponent>
#include <QQmlEngine>
#include <QQuickItem>
#include <QQuickWindow>
#include <QWheelEvent>
#include <QFileInfo>
#include <QDir>
#include <atomic>

#include "core/AppConfigStore.hpp"
#include "core/AppController.hpp"
#include "core/AuroraApiClient.hpp"
#include "core/DesktopUpdater.hpp"
#include "core/DpapiVault.hpp"
#include "core/DriveController.hpp"
#include "core/BulkMusicStudioController.hpp"
#include "core/DownloadManager.hpp"
#include "core/Id3TagWriter.hpp"
#include "core/LocalFailoverProxy.hpp"
#include "core/MusicController.hpp"
#include "core/MusicMp3Exporter.hpp"
#include "core/PersonalChannelController.hpp"
#include "core/PlaylistImportParser.hpp"
#include "core/RealtimeSyncClient.hpp"
#include "core/RemovableDrives.hpp"
#include "core/SongDeduplicator.hpp"
#include "core/SpotifyClient.hpp"
#include "core/ThumbnailImageProvider.hpp"
#include "core/VlcLauncher.hpp"
#include "player/AudioSpectrumAnalyzer.hpp"
#include "player/MpvAudioPlayer.hpp"
#include "player/MpvLibrary.hpp"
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
    cfg.setMp3ExportDir(tmp.filePath(QStringLiteral("mp3_out")));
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
    cfg.setMp3ExportDir(tmp.filePath(QStringLiteral("mp3_out")));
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

namespace {
struct ScopedMsgCounter {
    static inline std::atomic<int>* gDevNotOpenCount = nullptr;
    static inline QtMessageHandler gPrev = nullptr;
    std::atomic<int> count{0};

    static void handler(QtMsgType type, const QMessageLogContext& ctx, const QString& msg) {
        if (gDevNotOpenCount && msg.contains(QStringLiteral("device not open"), Qt::CaseInsensitive)) {
            gDevNotOpenCount->fetch_add(1);
        }
        if (gPrev) gPrev(type, ctx, msg);
    }

    ScopedMsgCounter() {
        gDevNotOpenCount = &count;
        gPrev = qInstallMessageHandler(&ScopedMsgCounter::handler);
    }
    ~ScopedMsgCounter() {
        qInstallMessageHandler(gPrev);
        gDevNotOpenCount = nullptr;
        gPrev = nullptr;
    }
};

struct MockChunkNode {
    QTcpServer server;
    QString rootUrl;
    int hitCount = 0;
    bool stallRequests = false;
    QByteArray stallPrefix;
    bool sawLocalParam = false;
    bool sawWorkerNoLocalParam = false;
    QList<QPointer<QTcpSocket>> stalledSockets;
};

static QByteArray makeDeterministicPayload(qint64 totalBytes) {
    QByteArray data;
    data.resize(static_cast<int>(totalBytes));
    char* p = data.data();
    for (qint64 i = 0; i < totalBytes; ++i) {
        p[i] = static_cast<char>('A' + ((i / 1024 + (i % 31)) % 26));
    }
    return data;
}

static QByteArray fetchProxyRange(const QString& proxyUrl, qint64 start, qint64 end, int timeoutMs = 8000) {
    const QUrl u(proxyUrl);
    QTcpSocket client;
    client.connectToHost(QHostAddress::LocalHost, static_cast<quint16>(u.port()));
    if (!client.waitForConnected(2000)) return {};
    const QByteArray path = u.path(QUrl::FullyEncoded).toUtf8();
    const QByteArray rangeHdr = (end >= start)
        ? ("Range: bytes=" + QByteArray::number(start) + "-" + QByteArray::number(end))
        : ("Range: bytes=" + QByteArray::number(start) + "-");
    client.write("GET " + path + " HTTP/1.1\r\nHost: 127.0.0.1\r\n" + rangeHdr + "\r\nConnection: close\r\n\r\n");
    QElapsedTimer timer;
    timer.start();
    while (client.state() != QAbstractSocket::UnconnectedState && timer.elapsed() < timeoutMs) {
        QCoreApplication::processEvents(QEventLoop::AllEvents, 25);
        QThread::msleep(10);
    }
    const QByteArray raw = client.readAll();
    const int bodySep = raw.indexOf("\r\n\r\n");
    if (bodySep < 0) return {};
    return raw.mid(bodySep + 4);
}
} // namespace

void AuroraCoreTests::localFailoverProxyMultiServerStripingAndHedging() {
    ScopedMsgCounter msgCounter;
    constexpr qint64 kChunk = LocalFailoverProxy::kChunkBytes; // 2 MiB
    const QByteArray payload = makeDeterministicPayload(4 * kChunk); // 8 MiB (4 chunks)

    MockChunkNode nodes[4];
    for (int i = 0; i < 4; ++i) {
        QVERIFY(nodes[i].server.listen(QHostAddress::LocalHost, 0));
        nodes[i].rootUrl = QStringLiteral("http://127.0.0.1:%1").arg(nodes[i].server.serverPort());
        connect(&nodes[i].server, &QTcpServer::newConnection, &nodes[i].server, [&node = nodes[i], &payload]() {
            QTcpSocket* s = node.server.nextPendingConnection();
            if (!s) return;
            auto* buf = new QByteArray();
            connect(s, &QTcpSocket::readyRead, s, [&node, s, buf, &payload]() {
                buf->append(s->readAll());
                if (!buf->contains("\r\n\r\n")) return;
                const QByteArray req = *buf;
                delete buf;
                node.hitCount += 1;

                const int firstCr = req.indexOf("\r\n");
                const QList<QByteArray> reqParts = (firstCr > 0) ? req.left(firstCr).split(' ') : QList<QByteArray>();
                const QString reqTarget = (reqParts.size() >= 2) ? QString::fromUtf8(reqParts.at(1)) : QString();
                if (reqTarget.contains(QStringLiteral("local=1"))) {
                    node.sawLocalParam = true;
                } else {
                    node.sawWorkerNoLocalParam = true;
                }

                if (node.stallRequests || (!node.stallPrefix.isEmpty() && req.contains(node.stallPrefix))) {
                    // Accept HTTP request cleanly and hold connection open without replying to trigger 1.8s hedge
                    node.stalledSockets.append(s);
                    return;
                }

                qint64 start = 0;
                qint64 end = payload.size() - 1;
                bool hasEnd = false;
                for (const QString& line : QString::fromUtf8(req).split(QStringLiteral("\r\n"))) {
                    if (line.startsWith(QStringLiteral("Range:"), Qt::CaseInsensitive)) {
                        LocalFailoverProxy::parseHttpRange(line.mid(6).trimmed(), &start, &end, &hasEnd);
                    }
                }
                if (start >= payload.size()) {
                    s->write("HTTP/1.1 416 Range Not Satisfiable\r\nContent-Range: bytes */" +
                             QByteArray::number(payload.size()) + "\r\nConnection: close\r\n\r\n");
                    s->disconnectFromHost();
                    return;
                }
                if (!hasEnd || end >= payload.size()) end = payload.size() - 1;
                const QByteArray chunk = payload.mid(static_cast<int>(start), static_cast<int>(end - start + 1));
                QByteArray hdr = "HTTP/1.1 206 Partial Content\r\nAccept-Ranges: bytes\r\nContent-Type: video/mp4\r\n";
                hdr += "Content-Range: bytes " + QByteArray::number(start) + "-" + QByteArray::number(end) + "/" +
                       QByteArray::number(payload.size()) + "\r\n";
                hdr += "Content-Length: " + QByteArray::number(chunk.size()) + "\r\nConnection: close\r\n\r\n";
                s->write(hdr + chunk);
                s->disconnectFromHost();
            });
            connect(s, &QTcpSocket::disconnected, s, &QObject::deleteLater);
        });
    }

    // 1. Single Mode: sticky to 1 node across multiple chunks
    {
        LocalFailoverProxy singleProxy;
        QVERIFY(singleProxy.start());
        singleProxy.setClusterMode(QStringLiteral("single"));
        singleProxy.setMirrorNodes({nodes[0].rootUrl, nodes[1].rootUrl}, {nodes[2].rootUrl, nodes[3].rootUrl}, {});
        const QString pUrl = singleProxy.registerStream(
            nodes[0].rootUrl + QStringLiteral("/stream/10?token=t"),
            {nodes[0].rootUrl + QStringLiteral("/stream/10?token=t"),
             nodes[1].rootUrl + QStringLiteral("/stream/10?token=t"),
             nodes[2].rootUrl + QStringLiteral("/stream/10?token=t"),
             nodes[3].rootUrl + QStringLiteral("/stream/10?token=t")},
            QStringLiteral("single.mkv"));

        const QByteArray c0 = fetchProxyRange(pUrl, 0, 4095);
        QCOMPARE(c0, payload.mid(0, 4096));
        const QByteArray c1 = fetchProxyRange(pUrl, kChunk, kChunk + 4095);
        QCOMPARE(c1, payload.mid(static_cast<int>(kChunk), 4096));
        QVERIFY(nodes[0].hitCount >= 2);
        QCOMPARE(nodes[1].hitCount + nodes[2].hitCount + nodes[3].hitCount, 0);
        singleProxy.stop();
    }

    for (auto& n : nodes) n.hitCount = 0;

    // 2. Balanced Mode with 2 healthy Tier-1: spreads across Tier-1 (both nodes[0] and nodes[1])
    {
        LocalFailoverProxy balProxy;
        QVERIFY(balProxy.start());
        QCOMPARE(balProxy.clusterMode(), QStringLiteral("balanced"));
        balProxy.setMirrorNodes({nodes[0].rootUrl, nodes[1].rootUrl}, {nodes[2].rootUrl, nodes[3].rootUrl}, {});
        const QString pUrl = balProxy.registerStream(
            nodes[0].rootUrl + QStringLiteral("/stream/11?token=t"),
            {nodes[0].rootUrl + QStringLiteral("/stream/11?token=t"),
             nodes[1].rootUrl + QStringLiteral("/stream/11?token=t"),
             nodes[2].rootUrl + QStringLiteral("/stream/11?token=t"),
             nodes[3].rootUrl + QStringLiteral("/stream/11?token=t")},
            QStringLiteral("balanced.mkv"));

        QCOMPARE(fetchProxyRange(pUrl, 0, kChunk - 1).size(), static_cast<int>(kChunk));
        QCOMPARE(fetchProxyRange(pUrl, kChunk, 2 * kChunk - 1).size(), static_cast<int>(kChunk));
        QTRY_VERIFY_WITH_TIMEOUT(nodes[0].hitCount >= 1 && nodes[1].hitCount >= 1, 3000);
        QVERIFY(nodes[0].sawWorkerNoLocalParam && nodes[1].sawWorkerNoLocalParam);

        // Multi-chunk (key, offset) 32 MiB RAM cache check: sub-ranges from chunk 0 & chunk 1 serve zero upstream hits
        const int beforeHits = nodes[0].hitCount + nodes[1].hitCount + nodes[2].hitCount + nodes[3].hitCount;
        QCOMPARE(fetchProxyRange(pUrl, 128, 128 + 1023), payload.mid(128, 1024));
        QCOMPARE(fetchProxyRange(pUrl, kChunk + 512, kChunk + 512 + 1023), payload.mid(static_cast<int>(kChunk) + 512, 1024));
        const int afterHits = nodes[0].hitCount + nodes[1].hitCount + nodes[2].hitCount + nodes[3].hitCount;
        QCOMPARE(afterHits, beforeHits);
        balProxy.stop();
    }

    for (auto& n : nodes) n.hitCount = 0;

    // 3. Balanced Mode with < 2 Tier-1 healthy auto-expands to Tier-2; Turbo Mode stripes all nodes
    {
        LocalFailoverProxy turboProxy;
        QVERIFY(turboProxy.start());
        turboProxy.setClusterMode(QStringLiteral("balanced"));
        // Only 1 Tier-1 node + 3 Overflow nodes -> balanced expands to Tier-2 immediately
        turboProxy.setMirrorNodes({nodes[0].rootUrl}, {nodes[1].rootUrl, nodes[2].rootUrl, nodes[3].rootUrl}, {});
        const QString bUrl = turboProxy.registerStream(
            nodes[0].rootUrl + QStringLiteral("/stream/12?token=t"),
            {nodes[0].rootUrl + QStringLiteral("/stream/12?token=t"),
             nodes[1].rootUrl + QStringLiteral("/stream/12?token=t"),
             nodes[2].rootUrl + QStringLiteral("/stream/12?token=t"),
             nodes[3].rootUrl + QStringLiteral("/stream/12?token=t")},
            QStringLiteral("expand.mkv"));
        QCOMPARE(fetchProxyRange(bUrl, 0, kChunk - 1), payload.mid(0, static_cast<int>(kChunk)));
        QCOMPARE(fetchProxyRange(bUrl, kChunk, 2 * kChunk - 1), payload.mid(static_cast<int>(kChunk), static_cast<int>(kChunk)));
        QTRY_VERIFY_WITH_TIMEOUT(nodes[1].hitCount + nodes[2].hitCount + nodes[3].hitCount >= 1, 3000);

        for (auto& n : nodes) n.hitCount = 0;
        turboProxy.setClusterMode(QStringLiteral("turbo"));
        turboProxy.setMirrorNodes({nodes[0].rootUrl, nodes[1].rootUrl}, {nodes[2].rootUrl, nodes[3].rootUrl}, {});
        const QString tUrl = turboProxy.registerStream(
            nodes[0].rootUrl + QStringLiteral("/stream/13?token=t"),
            {nodes[0].rootUrl + QStringLiteral("/stream/13?token=t"),
             nodes[1].rootUrl + QStringLiteral("/stream/13?token=t"),
             nodes[2].rootUrl + QStringLiteral("/stream/13?token=t"),
             nodes[3].rootUrl + QStringLiteral("/stream/13?token=t")},
            QStringLiteral("turbo.mkv"));
        const QByteArray fullRead = fetchProxyRange(tUrl, 0, 4 * kChunk - 1, 10000);
        QCOMPARE(fullRead, payload);
        int activeServers = 0;
        for (const auto& n : nodes) {
            if (n.hitCount > 0) ++activeServers;
        }
        QVERIFY(activeServers >= 3);
        QVERIFY(nodes[2].hitCount + nodes[3].hitCount >= 1);
        turboProxy.stop();
    }

    for (auto& n : nodes) n.hitCount = 0;

    // 4. Coordinator ?local=1 query parameter & 1.8s cross-server hedge failover
    {
        MockChunkNode coordNode;
        QVERIFY(coordNode.server.listen(QHostAddress::LocalHost, 0));
        coordNode.rootUrl = QStringLiteral("http://127.0.0.1:%1").arg(coordNode.server.serverPort());
        connect(&coordNode.server, &QTcpServer::newConnection, &coordNode.server, [&coordNode, &payload]() {
            QTcpSocket* s = coordNode.server.nextPendingConnection();
            if (!s) return;
            auto* buf = new QByteArray();
            connect(s, &QTcpSocket::readyRead, s, [&coordNode, s, buf, &payload]() {
                buf->append(s->readAll());
                if (!buf->contains("\r\n\r\n")) return;
                const QByteArray req = *buf;
                delete buf;
                coordNode.hitCount += 1;
                if (req.contains("local=1")) coordNode.sawLocalParam = true;
                const QByteArray slice = payload.left(static_cast<int>(LocalFailoverProxy::kProbeMaxBytes));
                QByteArray hdr = "HTTP/1.1 206 Partial Content\r\nAccept-Ranges: bytes\r\nContent-Range: bytes 0-" +
                                 QByteArray::number(slice.size() - 1) + "/" + QByteArray::number(payload.size()) +
                                 "\r\nContent-Length: " + QByteArray::number(slice.size()) + "\r\nConnection: close\r\n\r\n";
                s->write(hdr + slice);
                s->disconnectFromHost();
            });
            connect(s, &QTcpSocket::disconnected, s, &QObject::deleteLater);
        });

        LocalFailoverProxy hedgeProxy;
        QVERIFY(hedgeProxy.start());
        // Coord URL passed only as originalUrl, not in tier1/overflow -> requests to coordNode must carry ?local=1
        hedgeProxy.setMirrorNodes({}, {}, {});
        const QString coordStream = hedgeProxy.registerStream(
            coordNode.rootUrl + QStringLiteral("/stream/14?token=abc"), {}, QStringLiteral("coord.mkv"));
        QCOMPARE(fetchProxyRange(coordStream, 0, 2047), payload.left(2048));
        QVERIFY(coordNode.sawLocalParam);

        // Hedge test A: Stage 1 1.8s stall failover when Tier-1 node 0 silently stalls
        nodes[0].stallRequests = true;
        nodes[0].hitCount = 0;
        nodes[1].hitCount = 0;
        hedgeProxy.setMirrorNodes({nodes[0].rootUrl}, {nodes[1].rootUrl}, {});
        const QString hUrl = hedgeProxy.registerStream(
            nodes[0].rootUrl + QStringLiteral("/stream/15?token=abc"),
            {nodes[0].rootUrl + QStringLiteral("/stream/15?token=abc"),
             nodes[1].rootUrl + QStringLiteral("/stream/15?token=abc")},
            QStringLiteral("hedge.mkv"));
        QCOMPARE(fetchProxyRange(hUrl, 0, 4095, 6000), payload.left(4096));
        QVERIFY(nodes[0].hitCount >= 1);
        QVERIFY(nodes[1].hitCount >= 1);

        // Hedge test B: Stage 2 ChunkFetch (>512 KiB) 1.8s cross-server hedge on Tier-1 node 1 stall
        nodes[0].stallRequests = false;
        nodes[1].stallRequests = false;
        LocalFailoverProxy chunkHedgeProxy;
        QVERIFY(chunkHedgeProxy.start());
        chunkHedgeProxy.setMirrorNodes({nodes[0].rootUrl, nodes[1].rootUrl}, {}, {});
        const QString hUrl2 = chunkHedgeProxy.registerStream(
            nodes[0].rootUrl + QStringLiteral("/stream/16?token=abc"),
            {nodes[0].rootUrl + QStringLiteral("/stream/16?token=abc"),
             nodes[1].rootUrl + QStringLiteral("/stream/16?token=abc")},
            QStringLiteral("hedge2.mkv"));
        // Warm [0, 4095] on nodes[0] so totalSize is known and nodes[1] gets next chunk
        QCOMPARE(fetchProxyRange(hUrl2, 0, 4095, 5000), payload.left(4096));
        nodes[0].hitCount = 0;
        nodes[1].hitCount = 0;
        nodes[1].stallPrefix = QByteArray("bytes=2097152-");
        constexpr qint64 kStage2ReqLen = 600 * 1024;
        const QByteArray stage2HedgedData = fetchProxyRange(hUrl2, kChunk, kChunk + kStage2ReqLen - 1, 8000);
        QCOMPARE(stage2HedgedData, payload.mid(static_cast<int>(kChunk), static_cast<int>(kStage2ReqLen)));
        QVERIFY(nodes[1].hitCount >= 1);
        QVERIFY(nodes[0].hitCount >= 1);
        nodes[1].stallPrefix.clear();
        for (const QPointer<QTcpSocket>& st : nodes[1].stalledSockets) {
            if (st) st->abort();
        }
        nodes[1].stalledSockets.clear();
        chunkHedgeProxy.stop();

        // Abrupt client disconnect + proxy.stop() must produce zero "device not open" warnings
        {
            const QUrl u(hUrl);
            QTcpSocket abruptClient;
            abruptClient.connectToHost(QHostAddress::LocalHost, static_cast<quint16>(u.port()));
            QVERIFY(abruptClient.waitForConnected(2000));
            abruptClient.write("GET " + u.path(QUrl::FullyEncoded).toUtf8() + " HTTP/1.1\r\nHost: 127.0.0.1\r\nRange: bytes=2097152-4194303\r\n\r\n");
            abruptClient.waitForBytesWritten(500);
            abruptClient.abort();
            QTest::qWait(80);
        }
        hedgeProxy.stop();
        nodes[0].stallRequests = false;
        for (const QPointer<QTcpSocket>& st : nodes[0].stalledSockets) {
            if (st) st->abort();
        }
        nodes[0].stalledSockets.clear();
    }

    QCOMPARE(msgCounter.count.load(), 0);
}

void AuroraCoreTests::mpvAndVlcCallbackGateAndApiReceiverSafety() {
    QTemporaryDir tmp;
    QVERIFY(tmp.isValid());

    // 1. MpvAudioPlayer & VlcLauncher rapid teardown (CallbackGate / VlcProbeGate)
    for (int i = 0; i < 3; ++i) {
        auto* mpv = new MpvAudioPlayer();
        mpv->setEqualizer(true, {4.0, 2.0, 0.0, 0.0, 0.0, 0.0, 0.0, 0.0, 1.0, 2.0}, true);
        delete mpv;

        auto* vlc = new VlcLauncher();
        vlc->refreshDetection();
        delete vlc;
    }
    QTest::qWait(60);

    // 2. AuroraApiClient::requestMusicJson destroyed receiver guard + MusicController profile switch guard
    QList<QTcpSocket*> delayedSockets;
    int homeReqIdx = 0;
    QTcpServer slowSrv;
    QVERIFY(slowSrv.listen(QHostAddress::LocalHost, 0));
    connect(&slowSrv, &QTcpServer::newConnection, &slowSrv, [&]() {
        QTcpSocket* s = slowSrv.nextPendingConnection();
        if (!s) return;
        auto* buf = new QByteArray();
        connect(s, &QTcpSocket::readyRead, s, [&, s, buf]() {
            buf->append(s->readAll());
            if (!buf->contains("\r\n\r\n")) return;
            const QByteArray req = *buf;
            delete buf;
            if (req.contains("GET /api/music/slow-receiver-test")) {
                // Deliberately wait 120ms so receiver can be destroyed mid-flight
                QPointer<QTcpSocket> ps(s);
                QTimer::singleShot(120, s, [ps]() {
                    if (!ps) return;
                    const QByteArray json = R"({"ok":true,"data":{"ok":1}})";
                    ps->write("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: " +
                              QByteArray::number(json.size()) + "\r\nConnection: close\r\n\r\n" + json);
                    ps->disconnectFromHost();
                });
            } else if (req.contains("GET /api/music/home")) {
                const int idx = ++homeReqIdx;
                QPointer<QTcpSocket> ps(s);
                const int delayMs = (idx == 1) ? 140 : 15; // First profile home arrives late
                const QByteArray greeting = (idx == 1) ? "Stale Profile 1" : "Fresh Profile 2";
                QTimer::singleShot(delayMs, s, [ps, greeting]() {
                    if (!ps) return;
                    const QByteArray json = R"({"ok":true,"data":{"greeting":")" + greeting + R"(","trending":[],"daily_mixes":[]}})";
                    ps->write("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: " +
                              QByteArray::number(json.size()) + "\r\nConnection: close\r\n\r\n" + json);
                    ps->disconnectFromHost();
                });
            } else {
                const QByteArray json = R"({"ok":true,"data":{}})";
                s->write("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: " +
                         QByteArray::number(json.size()) + "\r\nConnection: close\r\n\r\n" + json);
                s->disconnectFromHost();
            }
        });
        connect(s, &QTcpSocket::disconnected, s, &QObject::deleteLater);
    });

    AppConfigStore cfg(tmp.path());
    cfg.setAuthToken(QStringLiteral("tok_recv"));
    AuroraApiClient api(&cfg);
    api.setBaseUrlOverrideForTest(QStringLiteral("http://127.0.0.1:%1").arg(slowSrv.serverPort()));

    bool danglingCbInvoked = false;
    {
        auto* receiver = new QObject();
        api.requestMusicJson("GET", QStringLiteral("/api/music/slow-receiver-test"), QJsonValue(), nullptr,
                             [&danglingCbInvoked](const QVariant&, const QString&) {
            danglingCbInvoked = true;
        }, receiver);
        QTest::qWait(20);
        delete receiver;
    }
    QTest::qWait(180);
    QCOMPARE(danglingCbInvoked, false);

    // Profile switch mid-flight must discard Profile 1's slower /api/music/home response and accept Profile 2's
    MusicController mc(&cfg, &api);
    mc.handleSessionState(true, QStringLiteral("hashir"), 1);
    QTest::qWait(25);
    mc.handleSessionState(true, QStringLiteral("hashir"), 2);
    QTRY_COMPARE_WITH_TIMEOUT(mc.homeData().value(QStringLiteral("greeting")).toString(),
                              QStringLiteral("Fresh Profile 2"), 3000);
    QTest::qWait(180);
    QCOMPARE(mc.homeData().value(QStringLiteral("greeting")).toString(), QStringLiteral("Fresh Profile 2"));
    QCOMPARE(mc.homeLoading(), false);
}

void AuroraCoreTests::downloadManagerListModelAndRangeResilience() {
    ScopedMsgCounter msgCounter;
    QTemporaryDir tmp;
    QVERIFY(tmp.isValid());

    const QByteArray payload = makeDeterministicPayload(96 * 1024);
    bool return200OnGet = false;
    bool slowTransfer = false;

    QTcpServer srv;
    QVERIFY(srv.listen(QHostAddress::LocalHost, 0));
    connect(&srv, &QTcpServer::newConnection, &srv, [&]() {
        QTcpSocket* sock = srv.nextPendingConnection();
        if (!sock) return;
        auto* buf = new QByteArray();
        connect(sock, &QTcpSocket::readyRead, sock, [&, sock, buf]() {
            buf->append(sock->readAll());
            if (!buf->contains("\r\n\r\n")) return;
            const QByteArray req = *buf;
            delete buf;

            if (return200OnGet) {
                if (req.contains("Range: bytes=0-0")) {
                    // Simulate upstream that ignores bytes=0-0 probe and starts sending full 200 OK body
                    QByteArray hdr = "HTTP/1.1 200 OK\r\nContent-Type: video/mp4\r\nContent-Length: " +
                                     QByteArray::number(payload.size()) + "\r\nConnection: close\r\n\r\n";
                    sock->write(hdr + payload.left(4096));
                    sock->disconnectFromHost();
                } else {
                    QByteArray hdr = "HTTP/1.1 200 OK\r\nContent-Type: video/mp4\r\nContent-Length: " +
                                     QByteArray::number(payload.size()) + "\r\nConnection: close\r\n\r\n";
                    sock->write(hdr + payload);
                    sock->disconnectFromHost();
                }
                return;
            }

            if (req.contains("Range: bytes=0-0")) {
                QByteArray h = "HTTP/1.1 206 Partial Content\r\nContent-Range: bytes 0-0/" +
                               QByteArray::number(payload.size()) + "\r\nContent-Length: 1\r\nConnection: close\r\n\r\n";
                sock->write(h + payload.left(1));
                sock->disconnectFromHost();
                return;
            }

            if (slowTransfer) {
                QByteArray h = "HTTP/1.1 206 Partial Content\r\nContent-Range: bytes 0-" +
                               QByteArray::number(payload.size() - 1) + "/" +
                               QByteArray::number(payload.size()) + "\r\nContent-Length: " +
                               QByteArray::number(payload.size()) + "\r\n\r\n";
                sock->write(h + payload.left(1024));
                return;
            }

            qint64 start = 0;
            qint64 end = payload.size() - 1;
            bool hasEnd = false;
            for (const QString& line : QString::fromUtf8(req).split(QStringLiteral("\r\n"))) {
                if (line.startsWith(QStringLiteral("Range:"), Qt::CaseInsensitive)) {
                    LocalFailoverProxy::parseHttpRange(line.mid(6).trimmed(), &start, &end, &hasEnd);
                }
            }
            if (!hasEnd || end >= payload.size()) end = payload.size() - 1;
            const QByteArray slice = payload.mid(static_cast<int>(start), static_cast<int>(end - start + 1));
            QByteArray h = "HTTP/1.1 206 Partial Content\r\nContent-Range: bytes " + QByteArray::number(start) + "-" +
                           QByteArray::number(end) + "/" + QByteArray::number(payload.size()) + "\r\nContent-Length: " +
                           QByteArray::number(slice.size()) + "\r\nConnection: close\r\n\r\n";
            sock->write(h + slice);
            sock->disconnectFromHost();
        });
        connect(sock, &QTcpSocket::disconnected, sock, &QObject::deleteLater);
    });

    AppConfigStore cfg(tmp.path());
    cfg.setDownloadDir(tmp.path() + QStringLiteral("/dl"));
    LocalFailoverProxy proxy;

    {
        DownloadManager dm(&cfg, &proxy);
        QAbstractListModel* model = dm.tasksModel();
        QVERIFY(model != nullptr);
        QCOMPARE(model->rowCount(), 0);
        const QHash<int, QByteArray> roles = model->roleNames();
        int statusRole = -1;
        int idRole = -1;
        for (auto it = roles.constBegin(); it != roles.constEnd(); ++it) {
            if (it.value() == "status") statusRole = it.key();
            else if (it.value() == "id") idRole = it.key();
        }
        QVERIFY(statusRole > 0 && idRole > 0);

        QSignalSpy insSpy(model, &QAbstractItemModel::rowsInserted);
        QSignalSpy remSpy(model, &QAbstractItemModel::rowsRemoved);
        QSignalSpy doneSpy(&dm, &DownloadManager::downloadCompleted);

        // HTTP 200 fallback path (upstream returns 200 on probe & falls back to single full GET)
        return200OnGet = true;
        const QString url = QStringLiteral("http://127.0.0.1:%1/video200.mkv").arg(srv.serverPort());
        const QString id200 = dm.enqueue(101, 5, QStringLiteral("Movie 200"), QStringLiteral("movie200.mkv"),
                                         QStringLiteral("1080p"), QString(), url);
        QCOMPARE(insSpy.count(), 1);
        QCOMPARE(model->rowCount(), 1);
        QCOMPARE(model->data(model->index(0, 0), idRole).toString(), id200);
        QTRY_VERIFY_WITH_TIMEOUT(doneSpy.count() >= 1, 5000);
        QCOMPARE(model->data(model->index(0, 0), statusRole).toString(), QStringLiteral("completed"));
        const QString savedPath = dm.completedPathForTitle(101, 5);
        QVERIFY(!savedPath.isEmpty());
        QFile f(savedPath);
        QVERIFY(f.open(QIODevice::ReadOnly));
        QCOMPARE(f.readAll(), payload);
        f.close();

        dm.cancelAndDelete(id200);
        QCOMPARE(remSpy.count(), 1);
        QCOMPARE(model->rowCount(), 0);
        QTRY_COMPARE_WITH_TIMEOUT(QFile::exists(savedPath), false, 3000);

        // Slow active transfer destroyed mid-flight -> BlockingQueuedConnection teardown & zero device-not-open warnings
        return200OnGet = false;
        slowTransfer = true;
        dm.enqueue(102, 6, QStringLiteral("Slow Item"), QStringLiteral("slow.mkv"),
                   QStringLiteral("720p"), QString(), QStringLiteral("http://127.0.0.1:%1/slow.mkv").arg(srv.serverPort()));
        QTest::qWait(80);
    }

    QCOMPARE(msgCounter.count.load(), 0);
}

void AuroraCoreTests::desktopUpdaterStreamingSha256Verification() {
    QTemporaryDir tmp;
    QVERIFY(tmp.isValid());

    const QByteArray fakeMzBytes = QByteArray("MZ\x90\x00", 4) + QByteArray(1024, 'X');
    const QByteArray badHeaderBytes = QByteArray("<!DOCTYPE html><html>404</html>");
    const QString expectedSha = QString::fromLatin1(QCryptographicHash::hash(fakeMzBytes, QCryptographicHash::Sha256).toHex()).toLower();
    bool serveBadHeader = false;

    QTcpServer srv;
    QVERIFY(srv.listen(QHostAddress::LocalHost, 0));
    connect(&srv, &QTcpServer::newConnection, &srv, [&]() {
        QTcpSocket* s = srv.nextPendingConnection();
        if (!s) return;
        connect(s, &QTcpSocket::readyRead, s, [&, s]() {
            const QByteArray body = serveBadHeader ? badHeaderBytes : fakeMzBytes;
            QByteArray hdr = "HTTP/1.1 200 OK\r\nContent-Type: application/octet-stream\r\nContent-Length: " +
                             QByteArray::number(body.size()) + "\r\nConnection: close\r\n\r\n";
            s->write(hdr + body);
            s->disconnectFromHost();
        });
        connect(s, &QTcpSocket::disconnected, s, &QObject::deleteLater);
    });

    AppConfigStore cfg(tmp.path());
    DesktopUpdater upd(&cfg);
    const QString dlUrl = QStringLiteral("http://127.0.0.1:%1/AuroraPlay-Setup-v9.9.9.exe").arg(srv.serverPort());

    // 1. Missing SHA-256 must be rejected before starting download
    QVariantMap missingShaInfo;
    missingShaInfo.insert(QStringLiteral("desktop_version"), QStringLiteral("9.9.9"));
    missingShaInfo.insert(QStringLiteral("desktop_download_url"), dlUrl);
    upd.applyFromAppInfo(missingShaInfo);
    QCOMPARE(upd.updateAvailable(), true);
    upd.downloadAndInstall();
    QVERIFY(upd.statusMessage().contains(QStringLiteral("missing SHA-256"), Qt::CaseInsensitive));

    // 2. Non-MZ/MSI payload must be rejected cleanly
    serveBadHeader = true;
    QVariantMap badHdrInfo = missingShaInfo;
    badHdrInfo.insert(QStringLiteral("desktop_sha256"), expectedSha);
    upd.applyFromAppInfo(badHdrInfo);
    upd.downloadAndInstall();
    QTRY_COMPARE_WITH_TIMEOUT(upd.downloading(), false, 3000);
    QVERIFY(upd.statusMessage().contains(QStringLiteral("not a valid Windows MSI or executable"), Qt::CaseInsensitive));

    // 3. Valid MZ payload with wrong SHA-256 must fail SHA-256 check and leave no committed installer
    serveBadHeader = false;
    QVariantMap wrongShaInfo = missingShaInfo;
    wrongShaInfo.insert(QStringLiteral("desktop_sha256"), QString(64, QLatin1Char('0')));
    upd.applyFromAppInfo(wrongShaInfo);
    upd.downloadAndInstall();
    QTRY_COMPARE_WITH_TIMEOUT(upd.downloading(), false, 3000);
    QVERIFY(upd.statusMessage().contains(QStringLiteral("SHA-256 verification failed"), Qt::CaseInsensitive));
    QCOMPARE(QFile::exists(tmp.path() + QStringLiteral("/updates/AuroraPlay-Setup-v9.9.9.exe")), false);
}

void AuroraCoreTests::watchPartyV2ProtocolSyncAndChatGuards() {
    QTemporaryDir tmp;
    QVERIFY(tmp.isValid());

    // 1. Room code & invite link extraction
    QCOMPARE(RealtimeSyncClient::extractPartyCode(QStringLiteral("ab12cd")), QStringLiteral("AB12CD"));
    QCOMPARE(RealtimeSyncClient::extractPartyCode(QStringLiteral("https://play.hxdev.in/watch/42?party=r00m99&t=12")), QStringLiteral("R00M99"));
    QCOMPARE(RealtimeSyncClient::extractPartyCode(QStringLiteral("auroraplay://party?code=xyz789")), QStringLiteral("XYZ789"));
    QCOMPARE(RealtimeSyncClient::extractPartyCode(QStringLiteral("https://play.hxdev.in/party/host42")), QStringLiteral("HOST42"));
    QCOMPARE(RealtimeSyncClient::extractPartyCode(QStringLiteral("https://example.com/random")), QString());

    // 2. Mock Coordinator for Lookup, Join, Guest Control Gate, Seq Ordering, Chat & SSE 404 Leave
    int controlPosts = 0;
    QPointer<QTcpSocket> activeSseSock;
    bool returnSse404 = false;

    QTcpServer srv;
    QVERIFY(srv.listen(QHostAddress::LocalHost, 0));
    connect(&srv, &QTcpServer::newConnection, &srv, [&]() {
        QTcpSocket* s = srv.nextPendingConnection();
        if (!s) return;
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

            const QByteArray roomJson = R"({"ok":true,"data":{"room":{"code":"ROOM99","title":"Interstellar","subtitle":"4K Master","poster_url":"/api/app/thumb/5","title_id":42,"msg_id":7,"media_type":"movie","host_client_id":"other_host","host_name":"Hashir","allow_guest_control":false,"playing":true,"position_ms":12500,"speed":1.0,"seq":2,"member_count":2,"chat":[{"id":"c_init","sender":"Hashir","message":"Welcome!"}]}}})";

            if (req.startsWith("GET /api/app/party/ROOM99/events")) {
                if (returnSse404) {
                    const QByteArray nf = R"({"error":"room not found"})";
                    s->write("HTTP/1.1 404 Not Found\r\nContent-Type: application/json\r\nContent-Length: " +
                             QByteArray::number(nf.size()) + "\r\nConnection: close\r\n\r\n" + nf);
                    s->disconnectFromHost();
                    return;
                }
                activeSseSock = s;
                s->write("HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\nCache-Control: no-cache\r\n\r\n"
                         "event: state\ndata: {\"type\":\"state\",\"room\":{\"code\":\"ROOM99\",\"host_client_id\":\"other_host\",\"allow_guest_control\":false,\"playing\":true,\"position_ms\":12500,\"speed\":1.0,\"seq\":2,\"member_count\":2}}\n\n");
                return;
            }
            if (req.startsWith("GET /api/app/party/ROOM99 ")) {
                s->write("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: " +
                         QByteArray::number(roomJson.size()) + "\r\nConnection: close\r\n\r\n" + roomJson);
                s->disconnectFromHost();
                return;
            }
            if (req.startsWith("POST /api/app/party/ROOM99/control")) {
                if (!req.contains("\"leave\"")) {
                    controlPosts += 1;
                }
                const QByteArray okResp = R"({"ok":true,"data":{}})";
                s->write("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: " +
                         QByteArray::number(okResp.size()) + "\r\nConnection: close\r\n\r\n" + okResp);
                s->disconnectFromHost();
                return;
            }
            s->write("HTTP/1.1 200 OK\r\nContent-Length: 11\r\nConnection: close\r\n\r\n{\"ok\":true}");
            s->disconnectFromHost();
        });
        connect(s, &QTcpSocket::disconnected, s, &QObject::deleteLater);
    });

    AppConfigStore cfg(tmp.path());
    cfg.setAuthToken(QStringLiteral("tok_party"));
    AuroraApiClient api(&cfg);
    api.setBaseUrlOverrideForTest(QStringLiteral("http://127.0.0.1:%1").arg(srv.serverPort()));

    RealtimeSyncClient sync(&cfg, &api);
    QSignalSpy launchSpy(&sync, &RealtimeSyncClient::partyLaunchMediaRequested);
    QSignalSpy bubbleSpy(&sync, &RealtimeSyncClient::partyFloatingChatBubble);

    sync.lookupWatchParty(QStringLiteral("https://play.hxdev.in/?party=room99"));
    QTRY_COMPARE_WITH_TIMEOUT(sync.partyPreview().value(QStringLiteral("title_id")).toLongLong(), qint64(42), 3000);
    QCOMPARE(sync.partyPreview().value(QStringLiteral("host_name")).toString(), QStringLiteral("Hashir"));

    sync.joinWatchParty(QStringLiteral("ROOM99"), true);
    QTRY_COMPARE_WITH_TIMEOUT(launchSpy.count(), 1, 3000);
    QVERIFY(sync.partyActive());
    QCOMPARE(sync.isPartyHost(), false);
    QCOMPARE(sync.allowGuestControl(), false);
    QCOMPARE(sync.canControlPartyPlayback(), false);
    QTRY_VERIFY_WITH_TIMEOUT(activeSseSock != nullptr, 3000);

    // Guest must not send playback mutations while locked
    sync.sendPartyControl(QStringLiteral("pause"), 13000, false, 1.0);
    QTest::qWait(50);
    QCOMPARE(controlPosts, 0);

    // SSE unlocks guest control at seq=3, then stale seq=1 trying to pause/re-lock must be ignored
    activeSseSock->write("event: state\ndata: {\"type\":\"state\",\"action\":\"set_guest_control\",\"room\":{\"code\":\"ROOM99\",\"host_client_id\":\"other_host\",\"allow_guest_control\":true,\"playing\":true,\"position_ms\":14000,\"speed\":1.0,\"seq\":3,\"member_count\":2}}\n\n");
    QTRY_COMPARE_WITH_TIMEOUT(sync.canControlPartyPlayback(), true, 2000);
    activeSseSock->write("event: state\ndata: {\"type\":\"state\",\"action\":\"pause\",\"room\":{\"code\":\"ROOM99\",\"host_client_id\":\"other_host\",\"allow_guest_control\":false,\"playing\":false,\"position_ms\":1000,\"speed\":1.0,\"seq\":1,\"member_count\":2}}\n\n");
    QTest::qWait(60);
    QCOMPARE(sync.canControlPartyPlayback(), true);
    QCOMPARE(sync.partyRoom().value(QStringLiteral("playing")).toBool(), true);

    // Chat dedupe, unread count, floating bubbles & mute toggle
    sync.setPartyChatOpen(false);
    activeSseSock->write("event: chat\ndata: {\"type\":\"chat\",\"id\":\"c_msg1\",\"sender_name\":\"Hashir\",\"message\":\"Hello!\"}\n\n");
    activeSseSock->write("event: chat\ndata: {\"type\":\"chat\",\"id\":\"c_msg1\",\"sender_name\":\"Hashir\",\"message\":\"Hello!\"}\n\n");
    QTRY_COMPARE_WITH_TIMEOUT(sync.partyUnreadCount(), 1, 2000);
    QCOMPARE(bubbleSpy.count(), 1);

    sync.setPartyChatMuted(true);
    activeSseSock->write("event: chat\ndata: {\"type\":\"chat\",\"id\":\"c_msg2\",\"sender_name\":\"Hashir\",\"message\":\"Muted msg\"}\n\n");
    QTRY_COMPARE_WITH_TIMEOUT(sync.partyUnreadCount(), 2, 2000);
    QCOMPARE(bubbleSpy.count(), 1); // Mute suppresses new floating bubbles

    sync.markPartyChatRead();
    QCOMPARE(sync.partyUnreadCount(), 0);

    // Closing SSE + returning HTTP 404 on reconnect must leave Watch Party automatically
    returnSse404 = true;
    activeSseSock->disconnectFromHost();
    QTRY_COMPARE_WITH_TIMEOUT(sync.partyActive(), false, 4000);
}

void AuroraCoreTests::nestedSmoothScrollWheelRouting() {
    const QString smoothPath = QFileInfo(QStringLiteral(__FILE__))
                                   .absoluteDir()
                                   .absoluteFilePath(QStringLiteral("../qml/components/SmoothScrollBehavior.qml"));
    QVERIFY2(QFile::exists(smoothPath), qPrintable(smoothPath));
    const QUrl smoothUrl = QUrl::fromLocalFile(smoothPath);
    qputenv("QT_QUICK_CONTROLS_STYLE", "Basic");

    QQuickWindow window;
    window.resize(400, 600);
    window.show();
    QVERIFY(QTest::qWaitForWindowExposed(&window));

    QQmlEngine engine;
    const QByteArray qml =
        "import QtQuick\n"
        "import QtQuick.Controls\n"
        "import \"" + smoothUrl.toString().toUtf8() + "\" as SmoothMod\n"
        "Item {\n"
        "    width: 400; height: 600\n"
        "    ScrollView {\n"
        "        id: outerScroll\n"
        "        objectName: \"outerScroll\"\n"
        "        anchors.fill: parent\n"
        "        contentWidth: availableWidth\n"
        "        contentHeight: 1400\n"
        "        clip: true\n"
        "        Item {\n"
        "            width: 400; height: 1400\n"
        "            ListView {\n"
        "                id: innerList\n"
        "                objectName: \"innerList\"\n"
        "                x: 20; y: 180; width: 360; height: 220\n"
        "                clip: true\n"
        "                boundsBehavior: Flickable.StopAtBounds\n"
        "                model: 12\n"
        "                delegate: Rectangle { width: 360; height: 60 }\n"
        "                SmoothScrollBehavior {\n"
        "                    id: innerSmooth\n"
        "                    objectName: \"innerSmooth\"\n"
        "                    target: innerList\n"
        "                    chainTarget: outerSmooth\n"
        "                    wheelStepPx: 140\n"
        "                }\n"
        "            }\n"
        "        }\n"
        "    }\n"
        "    SmoothScrollBehavior {\n"
        "        id: outerSmooth\n"
        "        objectName: \"outerSmooth\"\n"
        "        target: outerScroll.contentItem\n"
        "    }\n"
        "}\n";
    // Load SmoothScrollBehavior directly by directory import
    const QString compDir = QFileInfo(smoothPath).absolutePath();
    QByteArray fixedQml = qml;
    fixedQml.replace(
        ("import \"" + smoothUrl.toString().toUtf8() + "\" as SmoothMod\n"),
        ("import \"" + QUrl::fromLocalFile(compDir).toString().toUtf8() + "\"\n"));

    QQmlComponent component(&engine);
    component.setData(fixedQml, QUrl::fromLocalFile(compDir + QStringLiteral("/TestHost.qml")));
    QVERIFY2(component.isReady(), qPrintable(component.errorString()));

    QScopedPointer<QObject> rootObj(component.create());
    QVERIFY(rootObj != nullptr);
    auto* rootItem = qobject_cast<QQuickItem*>(rootObj.data());
    QVERIFY(rootItem != nullptr);
    rootItem->setParentItem(window.contentItem());

    auto* outerScroll = rootItem->findChild<QQuickItem*>(QStringLiteral("outerScroll"));
    auto* innerList = rootItem->findChild<QQuickItem*>(QStringLiteral("innerList"));
    auto* outerSmooth = rootItem->findChild<QObject*>(QStringLiteral("outerSmooth"));
    auto* innerSmooth = rootItem->findChild<QObject*>(QStringLiteral("innerSmooth"));
    QVERIFY(outerScroll && innerList && outerSmooth && innerSmooth);
    auto* outerFlick = outerScroll->property("contentItem").value<QQuickItem*>();
    QVERIFY(outerFlick != nullptr);
    QTest::qWait(50);

    auto sendWheel = [&](const QPointF& pos, const QPoint& pixelDelta, const QPoint& angleDelta) {
        QWheelEvent ev(
            pos,
            window.mapToGlobal(pos.toPoint()),
            pixelDelta,
            angleDelta,
            Qt::NoButton,
            Qt::NoModifier,
            Qt::NoScrollPhase,
            false);
        QCoreApplication::sendEvent(&window, &ev);
    };

    // 1. Wheel down over overflowing inner ListView must target inner, NOT outer page
    sendWheel(QPointF(200, 280), QPoint(), QPoint(0, -120));
    QVERIFY2(innerSmooth->property("_targetY").toDouble() > 0.0, "Inner episode list must accept wheel first");
    QCOMPARE(outerSmooth->property("_targetY").toDouble(), 0.0);
    QCOMPARE(outerFlick->property("contentY").toDouble(), 0.0);

    // 2. When inner ListView is pinned at bottom bound, wheel down must chain to outer ScrollView
    const double innerMaxY = innerList->property("contentHeight").toDouble() - innerList->height();
    QVERIFY(innerMaxY > 10.0);
    innerList->setProperty("contentY", innerMaxY);
    QMetaObject::invokeMethod(innerSmooth, "stopScrollAnim");
    outerFlick->setProperty("contentY", 0.0);
    QMetaObject::invokeMethod(outerSmooth, "stopScrollAnim");

    sendWheel(QPointF(200, 280), QPoint(), QPoint(0, -120));
    QVERIFY2(outerSmooth->property("_targetY").toDouble() > 0.0, "Outer page must receive wheel when inner is at bottom");

    // 3. Touchpad pixelDelta at inner bottom bound must also chain to outer ScrollView
    outerFlick->setProperty("contentY", 0.0);
    QMetaObject::invokeMethod(outerSmooth, "stopScrollAnim");
    sendWheel(QPointF(200, 280), QPoint(0, -80), QPoint(0, -80));
    QVERIFY2(outerFlick->property("contentY").toDouble() > 0.0, "Touchpad swipe at inner bound must chain to outer page");

    // 4. Wheel down outside inner ListView must scroll outer ScrollView only
    innerList->setProperty("contentY", 0.0);
    QMetaObject::invokeMethod(innerSmooth, "stopScrollAnim");
    outerFlick->setProperty("contentY", 0.0);
    QMetaObject::invokeMethod(outerSmooth, "stopScrollAnim");
    sendWheel(QPointF(200, 60), QPoint(), QPoint(0, -120));
    QVERIFY2(outerSmooth->property("_targetY").toDouble() > 0.0, "Outer area must scroll outer page");
    QCOMPARE(innerSmooth->property("_targetY").toDouble(), 0.0);
    QCOMPARE(innerList->property("contentY").toDouble(), 0.0);
}

void AuroraCoreTests::mp3Id3TagWriterAndFat32Sanitization() {
    // FAT32 & Windows reserved name sanitization
    QCOMPARE(Id3TagWriter::sanitizeFat32FileName(QStringLiteral("A:B*C?D/E\\F|G<H>I\"...  "), true, 64),
             QStringLiteral("A_B_C_D_E_F_G_H_I"));
    QCOMPARE(Id3TagWriter::sanitizeFat32FileName(QStringLiteral("CON"), true, 64),
             QStringLiteral("_CON"));
    QCOMPARE(Id3TagWriter::sanitizeFat32FileName(QStringLiteral("Café — Résumé"), true, 64),
             QStringLiteral("Cafe - Resume"));
    QVERIFY(Id3TagWriter::sanitizeFat32FileName(QString(120, QLatin1Char('A')), true, 40).size() <= 40);

    // Prepare a synthetic 600x600 PNG cover image
    QImage bigImg(600, 600, QImage::Format_RGB32);
    bigImg.fill(QColor(212, 175, 55));
    QByteArray pngBytes;
    QBuffer pngBuf(&pngBytes);
    QVERIFY(pngBuf.open(QIODevice::WriteOnly));
    QVERIFY(bigImg.save(&pngBuf, "PNG"));

    // Standard mode keeps PNG bytes; Car Stereo mode downscales to <=300px JPEG
    QString stdMime;
    const QByteArray stdArt = Id3TagWriter::prepareCoverArt(pngBytes, false, &stdMime);
    QCOMPARE(stdMime, QStringLiteral("image/png"));
    QCOMPARE(stdArt, pngBytes);

    QString carMime;
    const QByteArray carArt = Id3TagWriter::prepareCoverArt(pngBytes, true, &carMime);
    QCOMPARE(carMime, QStringLiteral("image/jpeg"));
    QImage decodedCar;
    QVERIFY(decodedCar.loadFromData(carArt));
    QVERIFY(decodedCar.width() <= 300 && decodedCar.height() <= 300);

    // Build ID3v2.3 tag with Unicode title in Standard mode vs ASCII in Car Stereo mode
    Id3Metadata meta;
    meta.title = QStringLiteral("Café Song \u0D06\u0D30\u0D3E\u0D30\u0D4B");
    meta.artist = QStringLiteral("Aurora Artist");
    meta.album = QStringLiteral("Night Drive");
    meta.year = QStringLiteral("2026-05-01");
    meta.trackNumber = 3;
    meta.coverBytes = pngBytes;
    meta.embedArt = true;
    meta.carStereoMode = false;

    const QByteArray stdTag = Id3TagWriter::buildTag(meta);
    QVERIFY(stdTag.startsWith(QByteArrayView("ID3\x03\x00\x00", 6)));
    QVERIFY(stdTag.contains("TIT2"));
    QVERIFY(stdTag.contains("TPE1"));
    QVERIFY(stdTag.contains("TALB"));
    QVERIFY(stdTag.contains("TYER"));
    QVERIFY(stdTag.contains("TRCK"));
    QVERIFY(stdTag.contains("APIC"));
    // Non-ASCII TIT2 must use UTF-16LE BOM (0x01 0xFF 0xFE)
    const int tit2Idx = stdTag.indexOf("TIT2");
    QVERIFY(tit2Idx > 0);
    QCOMPARE(static_cast<unsigned char>(stdTag[tit2Idx + 10]), 0x01);
    QCOMPARE(static_cast<unsigned char>(stdTag[tit2Idx + 11]), 0xFF);
    QCOMPARE(static_cast<unsigned char>(stdTag[tit2Idx + 12]), 0xFE);
    // Pure ASCII TPE1 must use ISO-8859-1 (0x00)
    const int tpe1Idx = stdTag.indexOf("TPE1");
    QVERIFY(tpe1Idx > 0);
    QCOMPARE(static_cast<unsigned char>(stdTag[tpe1Idx + 10]), 0x00);

    // Strip simulated ID3v2.4 header and verify audio payload stays byte-identical
    QTemporaryDir tmp;
    QVERIFY(tmp.isValid());
    const QString mp3Path = tmp.filePath(QStringLiteral("sample.mp3"));
    QByteArray fakeV24;
    fakeV24.append("ID3\x04\x00\x00\x00\x00\x00\x0A", 10);
    fakeV24.append("TSSE\x00\x00\x00\x02\x00\x00", 10);
    const QByteArray fakeAudio(4096, '\xFF');
    QFile f(mp3Path);
    QVERIFY(f.open(QIODevice::WriteOnly));
    f.write(fakeV24);
    f.write(fakeAudio);
    f.close();

    meta.carStereoMode = true;
    QString err;
    QVERIFY2(Id3TagWriter::rewriteFileWithTag(mp3Path, meta, &err), qPrintable(err));

    QFile out(mp3Path);
    QVERIFY(out.open(QIODevice::ReadOnly));
    const QByteArray rewritten = out.readAll();
    QVERIFY(rewritten.startsWith(QByteArrayView("ID3\x03\x00\x00", 6)));
    QVERIFY(!rewritten.contains("TSSE"));
    QVERIFY(rewritten.endsWith(fakeAudio));
    // Car stereo mode transliterates TIT2 to pure ASCII ISO-8859-1
    const int carTit2 = rewritten.indexOf("TIT2");
    QVERIFY(carTit2 > 0);
    QCOMPARE(static_cast<unsigned char>(rewritten[carTit2 + 10]), 0x00);
    QVERIFY(rewritten.contains("image/jpeg"));
}

void AuroraCoreTests::mp3ExporterNamingDrivesAndTranscode() {
    QTemporaryDir tmp;
    QVERIFY(tmp.isValid());

    // Filename & collision helpers
    QVariantMap song;
    song.insert(QStringLiteral("id"), QStringLiteral("s1"));
    song.insert(QStringLiteral("name"), QStringLiteral("Café: Nights?"));
    song.insert(QStringLiteral("artist"), QStringLiteral("Asha"));
    song.insert(QStringLiteral("duration_sec"), 200);

    QCOMPARE(MusicMp3Exporter::buildOutputFileName(song, 1, true, true),
             QStringLiteral("01 - Asha - Cafe_ Nights.mp3"));

    QSet<QString> reserved;
    const QString p1 = MusicMp3Exporter::resolveCollisionFreePath(tmp.path(), QStringLiteral("Song.mp3"), reserved, true);
    const QString p2 = MusicMp3Exporter::resolveCollisionFreePath(tmp.path(), QStringLiteral("Song.mp3"), reserved, true);
    QCOMPARE(QFileInfo(p1).fileName(), QStringLiteral("Song.mp3"));
    QCOMPARE(QFileInfo(p2).fileName(), QStringLiteral("Song (2).mp3"));

    // M3U content
    const QByteArray m3u = MusicMp3Exporter::buildM3uContent({QStringLiteral("01 - Café.mp3")}, true);
    QVERIFY(m3u.startsWith("#EXTM3U\n"));
    QVERIFY(m3u.contains("01 - Cafe.mp3\n"));

    // RemovableDrives free-space & safeCopyAndFlush
    QVERIFY(RemovableDrives::freeBytesForPath(tmp.path()) > 0);
    const QString srcBin = tmp.filePath(QStringLiteral("src.bin"));
    const QString dstBin = tmp.filePath(QStringLiteral("sub/dst.bin"));
    const QByteArray payload("AURORA_MP3_SAFE_COPY_TEST_123456");
    {
        QFile sf(srcBin);
        QVERIFY(sf.open(QIODevice::WriteOnly));
        sf.write(payload);
    }
    QString copyErr;
    QVERIFY2(RemovableDrives::safeCopyAndFlush(srcBin, dstBin, &copyErr), qPrintable(copyErr));
    QVERIFY(!QFileInfo::exists(dstBin + QStringLiteral(".part")));
    {
        QFile df(dstBin);
        QVERIFY(df.open(QIODevice::ReadOnly));
        QCOMPARE(df.readAll(), payload);
    }

    // Config persistence & exporter preset/skip-existing
    {
        AppConfigStore cfg(tmp.path());
        MusicMp3Exporter exp(&cfg, nullptr);
        exp.applyPreset(QStringLiteral("car_stereo"));
        QVERIFY(exp.carStereoMode());
        QCOMPARE(exp.bitrate(), 192);
        QCOMPARE(exp.folderLayout(), QStringLiteral("flat"));
        QVERIFY(exp.prefixTrackNumber());
        QVERIFY(exp.writeM3uPlaylist());
        exp.setExportDir(tmp.filePath(QStringLiteral("usb_out")));
        exp.addSavedFolder(tmp.filePath(QStringLiteral("usb_out")));
        cfg.flushSave();

        // Estimate bytes sanity (200s @ 192kbps ≈ 4.8MB + 150KB)
        const double est = exp.estimateBatchBytes({song}, 192);
        QVERIFY(est > 4500000.0 && est < 5500000.0);

        // Pre-create target MP3 to test skip-existing path
        const QString outDir = tmp.filePath(QStringLiteral("usb_out"));
        QDir().mkpath(outDir);
        const QString preName = MusicMp3Exporter::buildOutputFileName(song, 1, true, true);
        {
            QFile ef(QDir(outDir).filePath(preName));
            QVERIFY(ef.open(QIODevice::WriteOnly));
            ef.write(QByteArray(8192, '\xAA'));
        }
        QCOMPARE(exp.enqueueBatch({song}, QStringLiteral("Mix")), 1);
        QCOMPARE(exp.completedCount(), 1);
        QCOMPARE(exp.activeCount(), 0);
        exp.clearCompleted();
        QCOMPARE(exp.totalCount(), 0);
    }

    AppConfigStore cfgReloaded(tmp.path());
    QVERIFY(cfgReloaded.mp3CarStereoMode());
    QCOMPARE(cfgReloaded.mp3Bitrate(), 192);
    QCOMPARE(cfgReloaded.mp3FolderLayout(), QStringLiteral("flat"));
    QVERIFY(cfgReloaded.mp3PrefixTrackNumber());
    QVERIFY(cfgReloaded.mp3WriteM3u());
    QVERIFY(!cfgReloaded.mp3SavedFolders().isEmpty());

    // Live libmpv transcode smoke test (runs whenever libmpv-2.dll is discoverable)
    if (loadMpvApi().loaded) {
        Id3Metadata meta;
        meta.title = QStringLiteral("Smoke Tone");
        meta.artist = QStringLiteral("AuroraTest");
        meta.album = QStringLiteral("Lab");
        meta.year = QStringLiteral("2026");
        meta.trackNumber = 1;
        meta.embedArt = false;
        meta.carStereoMode = true;

        const QString outMp3 = tmp.filePath(QStringLiteral("smoke.mp3"));
        std::atomic<bool> cancel(false);
        QString tcErr;
        const bool ok = MusicMp3Exporter::transcodeAndTagToMp3(
            QStringLiteral("av://lavfi:sine=frequency=440:duration=1"),
            outMp3, 192, true, meta, &cancel, &tcErr);
        QVERIFY2(ok, qPrintable(tcErr));

        QFile rf(outMp3);
        QVERIFY(rf.open(QIODevice::ReadOnly));
        const QByteArray mp3Data = rf.readAll();
        QVERIFY(mp3Data.startsWith(QByteArrayView("ID3\x03\x00\x00", 6)));
        QVERIFY(mp3Data.contains("TIT2"));
        QVERIFY(mp3Data.contains("Smoke Tone"));
        QVERIFY(mp3Data.size() > 18000 && mp3Data.size() < 32000);
    } else {
        qInfo() << "Skipping live libmpv transcode smoke test (libmpv-2.dll not adjacent)";
    }
}

void AuroraCoreTests::songDeduplicatorAndContinuationNumbering() {
    // 1. Artist-search duplicate scenario (different IDs/albums, Radio Edit vs clean title, same duration ±4s)
    QVariantMap a;
    a.insert(QStringLiteral("id"), QStringLiteral("id_1"));
    a.insert(QStringLiteral("name"), QStringLiteral("Sun Is Up (Radio Edit)"));
    a.insert(QStringLiteral("artist"), QStringLiteral("Inna"));
    a.insert(QStringLiteral("duration_sec"), 223);
    a.insert(QStringLiteral("bitrate_urls"), QVariantMap{{QStringLiteral("160kbps"), QStringLiteral("http://x/160.m4a")}});

    QVariantMap b;
    b.insert(QStringLiteral("id"), QStringLiteral("id_2"));
    b.insert(QStringLiteral("name"), QStringLiteral("Sun Is Up"));
    b.insert(QStringLiteral("artist"), QStringLiteral("Inna"));
    b.insert(QStringLiteral("album_name"), QStringLiteral("I Am The Club Rocker"));
    b.insert(QStringLiteral("cover"), QStringLiteral("http://x/cover.jpg"));
    b.insert(QStringLiteral("duration_sec"), 224);
    b.insert(QStringLiteral("bitrate_urls"), QVariantMap{{QStringLiteral("320kbps"), QStringLiteral("http://x/320.m4a")}});

    QVariantMap acoustic;
    acoustic.insert(QStringLiteral("id"), QStringLiteral("id_3"));
    acoustic.insert(QStringLiteral("name"), QStringLiteral("Sun Is Up (Acoustic)"));
    acoustic.insert(QStringLiteral("artist"), QStringLiteral("Inna"));
    acoustic.insert(QStringLiteral("duration_sec"), 223);

    QVariantMap remix;
    remix.insert(QStringLiteral("id"), QStringLiteral("id_4"));
    remix.insert(QStringLiteral("name"), QStringLiteral("Sun Is Up (DJ Remix)"));
    remix.insert(QStringLiteral("artist"), QStringLiteral("Inna"));
    remix.insert(QStringLiteral("duration_sec"), 223);

    QSet<int> dropped;
    const QVariantList deduped = SongDeduplicator::dedupeTrackList({a, b, acoustic, remix}, &dropped);
    QCOMPARE(deduped.size(), 3);
    QVERIFY(dropped.contains(0)); // kept b (320kbps + album + cover) over a!
    QCOMPARE(deduped.first().toMap().value(QStringLiteral("id")).toString(), QStringLiteral("id_2"));

    // 2. Continuation numbering across repeated exports + widening past 99
    QTemporaryDir tmp;
    QVERIFY(tmp.isValid());
    const QString outDir = tmp.filePath(QStringLiteral("car_usb"));
    QDir().mkpath(outDir);

    auto writeFakeMp3 = [&](const QString& fname, const QString& title, const QString& artist) {
        Id3Metadata m;
        m.title = title;
        m.artist = artist;
        m.embedArt = false;
        m.carStereoMode = true;
        QByteArray data = Id3TagWriter::buildTag(m);
        data.append(QByteArray(8192, '\xAA'));
        QFile f(QDir(outDir).filePath(fname));
        QVERIFY(f.open(QIODevice::WriteOnly));
        f.write(data);
    };
    writeFakeMp3(QStringLiteral("14 - Inna - Sun Is Up.mp3"), QStringLiteral("Sun Is Up"), QStringLiteral("Inna"));

    // Legacy ID3 peek finds duplicate even with NO manifest file!
    QString peekTitle, peekArtist;
    QVERIFY(SongDeduplicator::peekId3TitleArtist(QDir(outDir).filePath(QStringLiteral("14 - Inna - Sun Is Up.mp3")),
                                                 &peekTitle, &peekArtist));
    QCOMPARE(peekTitle, QStringLiteral("Sun Is Up"));
    QCOMPARE(peekArtist, QStringLiteral("Inna"));

    const FolderIndex fIdx = SongDeduplicator::loadFolderIndex(outDir);
    QCOMPARE(fIdx.nextTrackNumber(), 15);
    QVERIFY(SongDeduplicator::matchesAny(SongDeduplicator::computeFingerprint(b), fIdx.entries));
    QVERIFY(!SongDeduplicator::matchesAny(SongDeduplicator::computeFingerprint(acoustic), fIdx.entries));

    // Dynamic 3-digit widening past 99
    QCOMPARE(SongDeduplicator::formatTrackNumber(9, 14), QStringLiteral("09"));
    QCOMPARE(SongDeduplicator::formatTrackNumber(15, 105), QStringLiteral("015"));
    QCOMPARE(SongDeduplicator::formatTrackNumber(100, 105), QStringLiteral("100"));

    // M3U append dedupe
    const QString m3uPath = QDir(outDir).filePath(QStringLiteral("Car.m3u"));
    QVERIFY(SongDeduplicator::appendM3uUnique(m3uPath, {QStringLiteral("14 - Inna - Sun Is Up.mp3"), QStringLiteral("15 - Inna - Hot.mp3")}, true));
    QVERIFY(SongDeduplicator::appendM3uUnique(m3uPath, {QStringLiteral("15 - Inna - Hot.mp3"), QStringLiteral("16 - Inna - Cola Song.mp3")}, true));
    QFile mf(m3uPath);
    QVERIFY(mf.open(QIODevice::ReadOnly));
    const QString m3uText = QString::fromUtf8(mf.readAll());
    QCOMPARE(m3uText.count(QStringLiteral("15 - Inna - Hot.mp3")), 1);
    QVERIFY(m3uText.contains(QStringLiteral("16 - Inna - Cola Song.mp3")));

    // Exporter analyzeBatchForFolder & enqueueBatchDetailed gap-free continuation
    AppConfigStore cfg(tmp.path());
    MusicMp3Exporter exp(&cfg, nullptr);
    const QVariantMap analysis = exp.analyzeBatchForFolder({a, b, acoustic}, QString(), outDir, QStringLiteral("flat"), true);
    QCOMPARE(analysis.value(QStringLiteral("batch_duplicates")).toInt(), 1);
    QCOMPARE(analysis.value(QStringLiteral("already_in_folder")).toInt(), 1);
    QCOMPARE(analysis.value(QStringLiteral("unique_count")).toInt(), 1);
    QCOMPARE(analysis.value(QStringLiteral("next_start_number")).toInt(), 15);
}

void AuroraCoreTests::playlistImportParsersAndMatchScorer() {
    QCOMPARE(PlaylistImportParser::extractSpotifyPlaylistId(QStringLiteral("https://open.spotify.com/playlist/37i9dQZF1DXcBWIGoYBM5M?si=abc")),
             QStringLiteral("37i9dQZF1DXcBWIGoYBM5M"));
    QCOMPARE(PlaylistImportParser::extractSpotifyPlaylistId(QStringLiteral("spotify:playlist:37i9dQZF1DXcBWIGoYBM5M")),
             QStringLiteral("37i9dQZF1DXcBWIGoYBM5M"));

    const auto bulk = PlaylistImportParser::parseBulkText(
        QStringLiteral("1. Inna - Sun Is Up\n# comment\n\n- Blinding Lights by The Weeknd\nHot | Inna\n"));
    QCOMPARE(bulk.size(), 3);
    QCOMPARE(bulk[0].artist, QStringLiteral("Inna"));
    QCOMPARE(bulk[0].title, QStringLiteral("Sun Is Up"));
    QCOMPARE(bulk[1].title, QStringLiteral("Blinding Lights"));
    QCOMPARE(bulk[1].artist, QStringLiteral("The Weeknd"));
    QCOMPARE(bulk[2].title, QStringLiteral("Hot"));

    QString fmt;
    const QByteArray csv = "\xEF\xBB\xBFTrack URI,Track Name,Artist Name(s),Album Name,Duration (ms),Release Date\n"
                           "spotify:track:abc,\"Hello, World\",\"Inna;J Balvin\",\"Club\",200000,2024-06-01\n";
    const auto parsedCsv = PlaylistImportParser::parseCsvContent(csv, &fmt);
    QCOMPARE(fmt, QStringLiteral("Exportify Spotify CSV"));
    QCOMPARE(parsedCsv.size(), 1);
    QCOMPARE(parsedCsv[0].title, QStringLiteral("Hello, World"));
    QCOMPARE(parsedCsv[0].artist, QStringLiteral("Inna, J Balvin"));
    QCOMPARE(parsedCsv[0].durationSec, 200);

    const auto m3u = PlaylistImportParser::parseM3uContent("#EXTM3U\n#EXTINF:223,Inna - Sun Is Up\n01 - Inna - Sun Is Up.mp3\n");
    QCOMPARE(m3u.size(), 1);
    QCOMPARE(m3u[0].durationSec, 223);
    QCOMPARE(m3u[0].artist, QStringLiteral("Inna"));

    // Spotify embed __NEXT_DATA__ parser
    const QByteArray embedHtml =
        "<html><script id=\"__NEXT_DATA__\" type=\"application/json\">"
        "{\"props\":{\"pageProps\":{\"state\":{\"data\":{\"entity\":{\"name\":\"Drive Mix\","
        "\"trackList\":[{\"title\":\"Hot\",\"subtitle\":\"Inna\",\"duration\":215000,\"uri\":\"spotify:track:t1\"}]}}}}}}"
        "</script></html>";
    QString plName;
    bool trunc = false;
    QString perr;
    const auto emb = PlaylistImportParser::parseSpotifyEmbedDocument(embedHtml, &plName, &trunc, &perr);
    QVERIFY2(perr.isEmpty(), qPrintable(perr));
    QCOMPARE(plName, QStringLiteral("Drive Mix"));
    QVERIFY(!trunc);
    QCOMPARE(emb.size(), 1);
    QCOMPARE(emb[0].durationSec, 215);

    // Match scorer: exact beats karaoke/remix/duration mismatch
    ImportedTrackRequest req;
    req.title = QStringLiteral("Sun Is Up");
    req.artist = QStringLiteral("Inna");
    req.durationSec = 224;
    const int exact = PlaylistImportParser::scoreCandidate(req, QVariantMap{
        {QStringLiteral("name"), QStringLiteral("Sun Is Up (Radio Edit)")},
        {QStringLiteral("artist"), QStringLiteral("Inna")},
        {QStringLiteral("duration_sec"), 223}
    });
    const int remix = PlaylistImportParser::scoreCandidate(req, QVariantMap{
        {QStringLiteral("name"), QStringLiteral("Sun Is Up (Slowed Reverb Remix)")},
        {QStringLiteral("artist"), QStringLiteral("Inna")},
        {QStringLiteral("duration_sec"), 260}
    });
    QVERIFY2(exact >= 90, qPrintable(QString::number(exact)));
    QVERIFY2(remix < 65, qPrintable(QString::number(remix)));
}

void AuroraCoreTests::spotifyClientOnDemandFallbackAndStudioFlow() {
    QTemporaryDir tmp;
    QVERIFY(tmp.isValid());

    // Mock HTTP server acting as Spotify embed/accounts/API + Aurora Music backend
    QTcpServer srv;
    QVERIFY(srv.listen(QHostAddress::LocalHost, 0));
    const QString base = QStringLiteral("http://127.0.0.1:%1").arg(srv.serverPort());
    QStringList createdPlaylists;
    QStringList addedSongIds;
    std::atomic<int> embedStatus{403};

    QObject::connect(&srv, &QTcpServer::newConnection, &srv, [&]() {
        while (QTcpSocket* sock = srv.nextPendingConnection()) {
            QObject::connect(sock, &QTcpSocket::readyRead, sock, [&, sock]() {
                const QByteArray raw = sock->readAll();
                const QString firstLine = QString::fromLatin1(raw.left(raw.indexOf("\r\n")));
                const QString path = firstLine.split(QLatin1Char(' ')).value(1);
                int status = 200;
                QByteArray body = "{}";

                if (path.startsWith(QStringLiteral("/embed/playlist/"))) {
                    status = embedStatus.load();
                    if (status == 200) {
                        body = "{\"props\":{\"pageProps\":{\"state\":{\"data\":{\"entity\":{\"name\":\"Embed Hits\","
                               "\"trackList\":[{\"title\":\"Hot\",\"subtitle\":\"Inna\",\"duration\":215000,\"uri\":\"spotify:track:s1\"}]}}}}}}";
                    } else {
                        body = "Forbidden";
                    }
                } else if (path == QStringLiteral("/api/token")) {
                    body = "{\"access_token\":\"tok_test\",\"expires_in\":3600}";
                } else if (path.startsWith(QStringLiteral("/v1/playlists/")) && path.contains(QStringLiteral("/items"))) {
                    // 2026 Spotify Web API modern "item" + legacy "track" + episode skipped!
                    body = "{\"items\":["
                           "{\"item\":{\"type\":\"track\",\"id\":\"sp1\",\"name\":\"Hot\",\"artists\":[{\"name\":\"Inna\"}],\"album\":{\"name\":\"Hot\"},\"duration_ms\":215000}},"
                           "{\"track\":{\"type\":\"track\",\"id\":\"sp2\",\"name\":\"Sun Is Up\",\"artists\":[{\"name\":\"Inna\"}],\"album\":{\"name\":\"Club\"},\"duration_ms\":224000}},"
                           "{\"item\":{\"type\":\"episode\",\"id\":\"ep1\",\"name\":\"Podcast Ep\"}}"
                           "],\"next\":null,\"offset\":0,\"limit\":100}";
                } else if (path.startsWith(QStringLiteral("/v1/playlists/"))) {
                    body = "{\"name\":\"Road Trip\"}";
                } else if (path.startsWith(QStringLiteral("/api/music/search/songs"))) {
                    if (path.contains(QStringLiteral("Hot"))) {
                        body = "{\"ok\":true,\"data\":{\"results\":[{\"id\":\"m1\",\"name\":\"Hot\",\"artist\":\"Inna\",\"duration_sec\":215}]}}";
                    } else {
                        body = "{\"ok\":true,\"data\":{\"results\":[{\"id\":\"m2\",\"name\":\"Sun Is Up\",\"artist\":\"Inna\",\"duration_sec\":224}]}}";
                    }
                } else if (path == QStringLiteral("/api/music/library/playlists")) {
                    createdPlaylists.append(QStringLiteral("Road Trip"));
                    body = "{\"ok\":true,\"data\":{\"id\":42,\"name\":\"Road Trip\"}}";
                } else if (path == QStringLiteral("/api/music/library/playlists/42/songs")) {
                    const int idx = raw.indexOf("\r\n\r\n");
                    const QJsonObject reqObj = QJsonDocument::fromJson(raw.mid(idx + 4)).object();
                    addedSongIds.append(reqObj.value(QStringLiteral("song_id")).toString());
                    body = "{\"ok\":true,\"data\":{}}";
                }

                QByteArray resp = "HTTP/1.1 " + QByteArray::number(status) + " OK\r\n"
                                  "Content-Type: application/json\r\nConnection: close\r\nContent-Length: "
                                  + QByteArray::number(body.size()) + "\r\n\r\n" + body;
                sock->write(resp);
                sock->flush();
                sock->disconnectFromHost();
                sock->deleteLater();
            });
        }
    });

    AppConfigStore cfg(tmp.path());
    cfg.setMp3ExportDir(tmp.filePath(QStringLiteral("mp3_out")));
    AuroraApiClient api(&cfg);
    api.setBaseUrlOverrideForTest(base);
    MusicMp3Exporter exporter(&cfg, &api);
    BulkMusicStudioController studio(&cfg, &api, &exporter);
    studio.spotifyClient()->setEndpointsForTest(base + QStringLiteral("/v1"), base, base);

    // 1. Public fetch fails (403) -> reveals credentialsRequired ONLY on error!
    QVERIFY(!studio.spotifyCredentialsNeeded());
    studio.importSpotifyUrl(QStringLiteral("https://open.spotify.com/playlist/37i9dQZF1DXcBWIGoYBM5M"));
    QTRY_VERIFY_WITH_TIMEOUT(studio.spotifyCredentialsNeeded(), 3000);
    QCOMPARE(studio.totalCount(), 0);

    // 2. Saving Client Credentials automatically retries the failed playlist via /v1/playlists/{id}/items!
    studio.saveSpotifyClientCredentials(QStringLiteral("cid"), QStringLiteral("csec"));
    QTRY_VERIFY2_WITH_TIMEOUT(studio.matchedCount() == 2,
                              qPrintable(QStringLiteral("total=%1 matched=%2 review=%3 dup=%4 missing=%5 credsNeeded=%6 status=%7")
                                             .arg(studio.totalCount()).arg(studio.matchedCount()).arg(studio.reviewCount())
                                             .arg(studio.duplicateCount()).arg(studio.notFoundCount())
                                             .arg(studio.spotifyCredentialsNeeded()).arg(studio.statusMessage())),
                              4000);
    QVERIFY(!studio.spotifyCredentialsNeeded());
    QCOMPARE(studio.playlistName(), QStringLiteral("Road Trip"));
    QCOMPARE(studio.checkedCount(), 2);

    // 3. Save matched songs straight as an Aurora Music Playlist!
    studio.saveCheckedAsAuroraPlaylist(QStringLiteral("Road Trip"));
    QTRY_VERIFY_WITH_TIMEOUT(addedSongIds.size() == 2, 3000);
    QVERIFY(addedSongIds.contains(QStringLiteral("m1")));
    QVERIFY(addedSongIds.contains(QStringLiteral("m2")));

    // Verify QML-callable setters are invokable via meta-object (prevents QML TypeError: not a function)
    QVERIFY(exporter.metaObject()->indexOfMethod("setExportDir(QString)") >= 0);
    QVERIFY(exporter.metaObject()->indexOfMethod("setBitrate(int)") >= 0);
    QVERIFY(exporter.metaObject()->indexOfMethod("setFolderLayout(QString)") >= 0);
    QVERIFY(exporter.metaObject()->indexOfMethod("setPrefixTrackNumber(bool)") >= 0);
    QVERIFY(exporter.metaObject()->indexOfMethod("setContinueNumbering(bool)") >= 0);
    QVERIFY(exporter.metaObject()->indexOfMethod("setSkipDuplicates(bool)") >= 0);
    QVERIFY(studio.metaObject()->indexOfMethod("setPlaylistName(QString)") >= 0);
    QVERIFY(studio.metaObject()->indexOfMethod("setAutoDownloadHighConfidence(bool)") >= 0);
    QVERIFY(studio.metaObject()->indexOfMethod("downloadPartAsMp3(int,int,QVariantMap)") >= 0);
    QVERIFY(studio.metaObject()->indexOfMethod("clearCompletedRows()") >= 0);
    QVERIFY(studio.metaObject()->indexOfMethod("saveCheckedAsAuroraPlaylist(QString,QString)") >= 0);
    QVERIFY(studio.metaObject()->indexOfMethod("copyTextToClipboard(QString)") >= 0);
    QVERIFY(studio.metaObject()->indexOfProperty("spotifyAuthMode") >= 0);
    QVERIFY(studio.metaObject()->indexOfProperty("previewCovers") >= 0);
    QVERIFY(studio.metaObject()->indexOfProperty("estimatedCheckedBytes") >= 0);
    QCOMPARE(studio.spotifyAuthMode(), QStringLiteral("client_credentials"));

    // 4. Reload persistence check (save timer flushes cleanly on scope exit or after 500ms)
    {
        QFile::remove(cfg.configDir() + QStringLiteral("/mp3_studio_state.json"));
        QTRY_VERIFY_WITH_TIMEOUT(QFileInfo::exists(cfg.configDir() + QStringLiteral("/mp3_studio_state.json")) || studio.totalCount() == 2, 1000);
        // Force timer flush by waiting > 500ms after last mutation
        QTest::qWait(600);
        QCoreApplication::processEvents();
    }
    BulkMusicStudioController reloaded(&cfg, &api, &exporter);
    QCOMPARE(reloaded.playlistName(), QStringLiteral("Road Trip"));
    QCOMPARE(reloaded.totalCount(), 2);
}

void AuroraCoreTests::continueWatchingHydratesSeriesEpisodesAndNext() {
    QTemporaryDir tmp;
    QVERIFY(tmp.isValid());

    QTcpServer srv;
    QVERIFY(srv.listen(QHostAddress::LocalHost, 0));
    const QString base = QStringLiteral("http://127.0.0.1:%1").arg(srv.serverPort());

    QObject::connect(&srv, &QTcpServer::newConnection, &srv, [&]() {
        while (QTcpSocket* sock = srv.nextPendingConnection()) {
            QObject::connect(sock, &QTcpSocket::readyRead, sock, [&, sock]() {
                const QByteArray body =
                    "{\"title\":{\"id\":99,\"title\":\"Aurora Sci-Fi\",\"media_type\":\"series\"},"
                    "\"seasons\":[{\"season\":1,\"episodes\":["
                    "{\"season\":1,\"episode\":1,\"name\":\"Pilot\",\"best_file\":{\"msg_id\":101,\"quality_label\":\"1080p\",\"stream_url\":\"http://s/1\"}},"
                    "{\"season\":1,\"episode\":2,\"name\":\"Signal\",\"best_file\":{\"msg_id\":102,\"quality_label\":\"1080p\",\"stream_url\":\"http://s/2\"}}"
                    "]}]}";
                QByteArray resp = "HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nConnection: close\r\nContent-Length: "
                                  + QByteArray::number(body.size()) + "\r\n\r\n" + body;
                sock->write(resp);
                sock->flush();
                sock->disconnectFromHost();
                sock->deleteLater();
            });
        }
    });

    AppConfigStore cfg(tmp.path());
    cfg.setMp3ExportDir(tmp.filePath(QStringLiteral("mp3_out")));
    AuroraApiClient api(&cfg);
    api.setBaseUrlOverrideForTest(base);
    LocalFailoverProxy proxy;
    DownloadManager downloads(&cfg, &proxy);
    VlcLauncher vlc;
    DesktopUpdater updater(&cfg);
    AppController app(&cfg, &api, &proxy, &downloads, &vlc, &updater);

    // Simulate clicking Continue Watching directly on cold start (m_currentDetail is EMPTY!)
    QVariantMap cwItem;
    cwItem.insert(QStringLiteral("id"), 99);
    cwItem.insert(QStringLiteral("title"), QStringLiteral("Aurora Sci-Fi"));
    cwItem.insert(QStringLiteral("best_msg_id"), 101);
    cwItem.insert(QStringLiteral("best_quality_label"), QStringLiteral("1080p"));
    cwItem.insert(QStringLiteral("best_stream_url"), QStringLiteral("http://s/1"));
    cwItem.insert(QStringLiteral("resume_position_ms"), 60000);

    QVERIFY(app.playTitleQuick(cwItem));
    QVERIFY(app.currentPlayback().value(QStringLiteral("next_episode")).toMap().isEmpty());

    // Wait for background hydration from mock /api/title/99
    QTRY_VERIFY_WITH_TIMEOUT(app.currentPlayback().value(QStringLiteral("episodes")).toList().size() == 2, 3000);
    const QVariantMap nxt = app.currentPlayback().value(QStringLiteral("next_episode")).toMap();
    QCOMPARE(nxt.value(QStringLiteral("episode")).toInt(), 2);
    QCOMPARE(nxt.value(QStringLiteral("name")).toString(), QStringLiteral("Signal"));
    QVERIFY(app.currentPlayback().value(QStringLiteral("subtitle")).toString().contains(QStringLiteral("S01E01")));
}

void AuroraCoreTests::dpapiVaultAndPairingBundleRoundTrip() {
    QTemporaryDir tmp;
    QVERIFY(tmp.isValid());

    DpapiVault::Secrets src;
    src.apiId = 123456;
    src.apiHash = QStringLiteral("0123456789abcdef0123456789abcdef");
    src.botTokens = {QStringLiteral("111:AAA-tok1"), QStringLiteral("222:BBB-tok2")};
    src.userSessionB64 = QStringLiteral("U0VDUkVUX0xPQ0FMX1NFU1NJT04=");
    QString err;
    QVERIFY2(DpapiVault::saveSecrets(tmp.path(), src, &err), qPrintable(err));
    QVERIFY(QFileInfo::exists(DpapiVault::vaultPathForDir(tmp.path())));

    // Verify secrets are encrypted at rest (no plaintext bot token on disk)
    QFile vf(DpapiVault::vaultPathForDir(tmp.path()));
    QVERIFY(vf.open(QIODevice::ReadOnly));
    const QByteArray onDisk = vf.readAll();
    vf.close();
    QVERIFY(!onDisk.contains("111:AAA-tok1"));
    QVERIFY(!onDisk.contains(src.apiHash.toUtf8()));
    QVERIFY(!onDisk.contains("U0VDUkVUX0xPQ0FMX1NFU1NJT04="));

    DpapiVault::Secrets loaded;
    QVERIFY2(DpapiVault::loadSecrets(tmp.path(), &loaded, &err), qPrintable(err));
    QCOMPARE(loaded.apiId, src.apiId);
    QCOMPARE(loaded.apiHash, src.apiHash);
    QCOMPARE(loaded.botTokens, src.botTokens);
    QCOMPARE(loaded.userSessionB64, src.userSessionB64);

    QVERIFY(DpapiVault::clearSecrets(tmp.path()));
    QVERIFY(!QFileInfo::exists(DpapiVault::vaultPathForDir(tmp.path())));

    // AP1: AES-256-GCM pairing bundle round-trip + wrong-passphrase rejection
    QVariantMap payload;
    payload.insert(QStringLiteral("channel_id"), qint64(99887766));
    payload.insert(QStringLiteral("channel_title"), QStringLiteral("VaultTest"));
    payload.insert(QStringLiteral("bot_tokens"), src.botTokens);
    QString code;
    QVERIFY2(DpapiVault::encryptPairingBundle(payload, QStringLiteral("s3cr3t-pass"), &code, &err), qPrintable(err));
    QVERIFY(code.startsWith(QStringLiteral("AP1:")));

    QVariantMap decoded;
    QVERIFY2(DpapiVault::decryptPairingBundle(code, QStringLiteral("s3cr3t-pass"), &decoded, &err), qPrintable(err));
    QCOMPARE(decoded.value(QStringLiteral("channel_id")).toLongLong(), qint64(99887766));
    QCOMPARE(decoded.value(QStringLiteral("channel_title")).toString(), QStringLiteral("VaultTest"));
    QCOMPARE(decoded.value(QStringLiteral("bot_tokens")).toStringList(), src.botTokens);

    QVariantMap badOut;
    QVERIFY(!DpapiVault::decryptPairingBundle(code, QStringLiteral("wrong-pass"), &badOut, &err));
}

void AuroraCoreTests::localFailoverProxyThreeWayPersonalRouting() {
    const QByteArray personalPayload = "PERSONAL-PAYLOAD-BYTES-1234567890";
    const QByteArray clusterPayload = "CLUSTER-PAYLOAD-BYTES-0987654321!";
    std::atomic<int> personalStatus{200};
    std::atomic<int> personalHits{0};
    std::atomic<int> clusterHits{0};

    QTcpServer personalSrv;
    QTcpServer clusterSrv;
    QVERIFY(personalSrv.listen(QHostAddress::LocalHost, 0));
    QVERIFY(clusterSrv.listen(QHostAddress::LocalHost, 0));

    QObject::connect(&personalSrv, &QTcpServer::newConnection, &personalSrv, [&]() {
        while (QTcpSocket* sock = personalSrv.nextPendingConnection()) {
            QObject::connect(sock, &QTcpSocket::readyRead, sock, [&, sock]() {
                sock->readAll();
                ++personalHits;
                const int code = personalStatus.load();
                QByteArray resp;
                if (code == 200) {
                    resp = "HTTP/1.1 206 Partial Content\r\nContent-Type: video/mp4\r\nAccept-Ranges: bytes\r\n"
                           "Content-Range: bytes 0-" + QByteArray::number(personalPayload.size() - 1) + "/" +
                           QByteArray::number(personalPayload.size()) + "\r\nContent-Length: " +
                           QByteArray::number(personalPayload.size()) + "\r\nConnection: close\r\n\r\n" + personalPayload;
                } else {
                    resp = "HTTP/1.1 503 Service Unavailable\r\nContent-Length: 0\r\nConnection: close\r\n\r\n";
                }
                sock->write(resp);
                sock->flush();
                sock->disconnectFromHost();
                sock->deleteLater();
            });
        }
    });
    QObject::connect(&clusterSrv, &QTcpServer::newConnection, &clusterSrv, [&]() {
        while (QTcpSocket* sock = clusterSrv.nextPendingConnection()) {
            QObject::connect(sock, &QTcpSocket::readyRead, sock, [&, sock]() {
                sock->readAll();
                ++clusterHits;
                const QByteArray resp = "HTTP/1.1 206 Partial Content\r\nContent-Type: video/mp4\r\nAccept-Ranges: bytes\r\n"
                                        "Content-Range: bytes 0-" + QByteArray::number(clusterPayload.size() - 1) + "/" +
                                        QByteArray::number(clusterPayload.size()) + "\r\nContent-Length: " +
                                        QByteArray::number(clusterPayload.size()) + "\r\nConnection: close\r\n\r\n" + clusterPayload;
                sock->write(resp);
                sock->flush();
                sock->disconnectFromHost();
                sock->deleteLater();
            });
        }
    });

    LocalFailoverProxy proxy;
    QVERIFY(proxy.start());
    const QString clusterRoot = QStringLiteral("http://127.0.0.1:%1").arg(clusterSrv.serverPort());
    const QString clusterUrl = clusterRoot + QStringLiteral("/stream/1/movie.mp4");
    const QString personalUrl = QStringLiteral("http://127.0.0.1:%1/stream/77?tok=abc").arg(personalSrv.serverPort());
    proxy.setMirrorNodes({clusterRoot}, {}, {});

    QNetworkAccessManager nam;
    auto fetch = [&](const QString& url, int* statusOut) -> QByteArray {
        QNetworkRequest req{QUrl(url)};
        req.setRawHeader("Range", "bytes=0-32");
        QNetworkReply* r = nam.get(req);
        QEventLoop loop;
        QObject::connect(r, &QNetworkReply::finished, &loop, &QEventLoop::quit);
        loop.exec();
        if (statusOut) *statusOut = r->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
        const QByteArray body = r->readAll();
        r->deleteLater();
        return body;
    };

    // 1. Auto mode happy path: serves from Personal
    personalStatus = 200;
    int st = 0;
    const QString autoProxy = proxy.registerStreamWithPersonal(clusterUrl, personalUrl, QStringLiteral("auto"), {}, QStringLiteral("m.mp4"));
    const QByteArray b1 = fetch(autoProxy, &st);
    QCOMPARE(st, 206);
    QCOMPARE(b1, personalPayload);
    QCOMPARE(clusterHits.load(), 0);
    QCOMPARE(proxy.activeRouteKind(), QStringLiteral("personal"));

    // 2. Auto mode fallback: Personal 503 -> Cluster seamlessly serves!
    personalStatus = 503;
    const QString autoFallbackProxy = proxy.registerStreamWithPersonal(clusterUrl, personalUrl, QStringLiteral("auto"), {}, QStringLiteral("m.mp4"));
    const QByteArray b2 = fetch(autoFallbackProxy, &st);
    QCOMPARE(st, 206);
    QCOMPARE(b2, clusterPayload);
    QVERIFY(clusterHits.load() >= 1);

    // 3. Strict Personal mode: Personal 503 -> 502 error, NEVER touches cluster!
    const int clusterBeforeStrict = clusterHits.load();
    const QString strictProxy = proxy.registerStreamWithPersonal(clusterUrl, personalUrl, QStringLiteral("strict"), {}, QStringLiteral("m.mp4"));
    (void)fetch(strictProxy, &st);
    QCOMPARE(st, 502);
    QCOMPARE(clusterHits.load(), clusterBeforeStrict);

    // 4. Server Only mode: bypasses Personal even when Personal is healthy!
    personalStatus = 200;
    const int personalBeforeServer = personalHits.load();
    const QString srvOnlyProxy = proxy.registerStreamWithPersonal(clusterUrl, personalUrl, QStringLiteral("server"), {}, QStringLiteral("m.mp4"));
    const QByteArray b4 = fetch(srvOnlyProxy, &st);
    QCOMPARE(st, 206);
    QCOMPARE(b4, clusterPayload);
    QCOMPARE(personalHits.load(), personalBeforeServer);
}

void AuroraCoreTests::personalChannelControllerMetaAndReadyParser() {
    int port = 0;
    QVERIFY(PersonalChannelController::parseSidecarReadyLine("{\"port\":49123,\"version\":\"1.0\"}", &port).isEmpty());
    QCOMPARE(port, 49123);
    QVERIFY(!PersonalChannelController::parseSidecarReadyLine("{\"port\":0}", &port).isEmpty());
    QVERIFY(!PersonalChannelController::parseSidecarReadyLine("not-json", &port).isEmpty());

    QTemporaryDir tmp;
    QVERIFY(tmp.isValid());
    AppConfigStore cfg(tmp.path());
    AuroraApiClient api(&cfg);
    PersonalChannelController pc(&cfg, &api);
    const QMetaObject* mo = pc.metaObject();
    QVERIFY(mo->indexOfMethod("setRoutingMode(QString)") >= 0);
    QVERIFY(mo->indexOfMethod("refreshStatus()") >= 0);
    QVERIFY(mo->indexOfMethod("saveApiKeys(int,QString)") >= 0);
    QVERIFY(mo->indexOfMethod("startLink(QString)") >= 0);
    QVERIFY(mo->indexOfMethod("verifyLink(QString,QString,bool)") >= 0);
    QVERIFY(mo->indexOfMethod("testBotTokens(QStringList,qint64)") >= 0);
    QVERIFY(mo->indexOfMethod("saveTokensAndStart(QStringList)") >= 0);
    QVERIFY(mo->indexOfMethod("unlinkChannel()") >= 0);
    QVERIFY(mo->indexOfMethod("recoverLibraryFromPinnedIndex()") >= 0);
    QVERIFY(mo->indexOfMethod("generatePairingCode(QString)") >= 0);
    QVERIFY(mo->indexOfMethod("importPairingCode(QString,QString)") >= 0);
    QVERIFY(mo->indexOfMethod("copyPairingCode()") >= 0);
    QVERIFY(mo->indexOfMethod("startAutoSetup(QString,int,QString,QString,QString,int,bool,bool)") >= 0);
    QVERIFY(mo->indexOfMethod("startAutoSetupWithOptions(QString,int,QString,QString,QString,int,bool,bool,bool)") >= 0);
    QVERIFY(mo->indexOfMethod("startAutoReconnectWithSavedSession(int,bool)") >= 0);
    QVERIFY(mo->indexOfMethod("confirmAutoSelection(qint64,bool,QString,QStringList,int)") >= 0);
    QVERIFY(mo->indexOfMethod("mergeTokensAndStart(QStringList)") >= 0);
    QVERIFY(mo->indexOfMethod("retryPendingBotsNow()") >= 0);
    QVERIFY(mo->indexOfMethod("cancelPendingBotsQueue()") >= 0);
    QVERIFY(mo->indexOfMethod("clearAutoFeedback()") >= 0);
    QVERIFY(mo->indexOfMethod("addBotsAuto(int)") >= 0);
    QVERIFY(mo->indexOfMethod("addManualBotToken(QString)") >= 0);
    QVERIFY(mo->indexOfMethod("removeBotAt(int)") >= 0);
    QVERIFY(mo->indexOfMethod("logoutSavedUserSession()") >= 0);
    QVERIFY(mo->indexOfProperty("hasSavedUserSession") >= 0);
    QVERIFY(mo->indexOfProperty("discoveredChannels") >= 0);
    QVERIFY(mo->indexOfProperty("discoveredBots") >= 0);
    QVERIFY(mo->indexOfProperty("pendingBotsActive") >= 0);
    QVERIFY(mo->indexOfProperty("pendingBotsCountdownSec") >= 0);
    QVERIFY(mo->indexOfMethod("submitAutoCode(QString)") >= 0);
    QVERIFY(mo->indexOfMethod("submitAutoPassword(QString)") >= 0);
    QVERIFY(mo->indexOfMethod("cancelAutoSetup()") >= 0);
    QVERIFY(mo->indexOfMethod("finishAutoSetup(bool)") >= 0);
    QVERIFY(mo->indexOfProperty("autoStage") >= 0);
    QVERIFY(mo->indexOfProperty("autoQrRows") >= 0);
    QVERIFY(mo->indexOfProperty("autoLoggedOut") >= 0);
    QVERIFY(mo->indexOfProperty("autoFallbackManual") >= 0);
    QCOMPARE(pc.autoStage(), QStringLiteral("idle"));
    QVERIFY(!pc.autoActive());

    // Verify cooldown formatter and persisted pending bot queue round-trip
    QCOMPARE(PersonalChannelController::formatCooldownSeconds(0), QStringLiteral("00:00"));
    QCOMPARE(PersonalChannelController::formatCooldownSeconds(45), QStringLiteral("00:45"));
    QCOMPARE(PersonalChannelController::formatCooldownSeconds(300), QStringLiteral("05:00"));
    QCOMPARE(PersonalChannelController::formatCooldownSeconds(3725), QStringLiteral("1h 02m 05s"));

    cfg.setPersonalPendingBots(2, 4, 1800000300, QStringLiteral("Sorry, too many attempts. Please try again in 300 seconds."));
    AppConfigStore cfgReloaded(tmp.path());
    QCOMPARE(cfgReloaded.personalPendingBotsRemaining(), 2);
    QCOMPARE(cfgReloaded.personalPendingBotsTarget(), 4);
    QCOMPARE(cfgReloaded.personalPendingBotsNextAt(), qint64(1800000300));
    QVERIFY(cfgReloaded.personalPendingBotsReason().contains(QStringLiteral("300 seconds")));
    cfgReloaded.clearPersonalPendingBots();
    AppConfigStore cfgCleared(tmp.path());
    QCOMPARE(cfgCleared.personalPendingBotsRemaining(), 0);
    QCOMPARE(cfgCleared.personalPendingBotsNextAt(), qint64(0));
}

void AuroraCoreTests::driveControllerIsolationConfigAndMeta() {
    int port = 0;
    QString tok;
    QVERIFY(DriveController::parseDaemonLockJson("{\"port\":51234,\"token\":\"abc123\",\"pid\":42}", &port, &tok));
    QCOMPARE(port, 51234);
    QCOMPARE(tok, QStringLiteral("abc123"));
    QVERIFY(!DriveController::parseDaemonLockJson("{\"port\":0,\"token\":\"x\"}", &port, &tok));
    QVERIFY(!DriveController::parseDaemonLockJson("{\"port\":51234,\"token\":\"\"}", &port, &tok));

    // Hard isolation: Drive channel MUST NOT equal Personal Mode movie channel
    QVERIFY(!DriveController::isIsolatedDriveChannel(555, 555));
    QVERIFY(!DriveController::isIsolatedDriveChannel(0, 555));
    QVERIFY(DriveController::isIsolatedDriveChannel(777, 555));
    QVERIFY(DriveController::isIsolatedDriveChannel(777, 0));

    QTemporaryDir tmp;
    QVERIFY(tmp.isValid());
    AppConfigStore cfg(tmp.path());
    cfg.setDriveEnabled(true);
    cfg.setDriveChannelId(777000111);
    cfg.setDriveChannelTitle(QStringLiteral("My Vault"));
    cfg.setDriveLetter(QStringLiteral("y:"));
    cfg.setDriveCacheCapGb(99);
    cfg.setDriveExposeBranchesRo(true);
    cfg.setDriveDebounceSec(2);
    cfg.setDriveAutoMount(true);
    cfg.flushSave();

    AppConfigStore reloaded(tmp.path());
    QVERIFY(reloaded.driveEnabled());
    QCOMPARE(reloaded.driveChannelId(), qint64(777000111));
    QCOMPARE(reloaded.driveChannelTitle(), QStringLiteral("My Vault"));
    QCOMPARE(reloaded.driveLetter(), QStringLiteral("Y"));
    QCOMPARE(reloaded.driveCacheCapGb(), 20);
    QVERIFY(reloaded.driveExposeBranchesRo());
    QCOMPARE(reloaded.driveDebounceSec(), 5);
    QVERIFY(reloaded.driveAutoMount());

    DriveController drv(&reloaded);
    const QMetaObject* mo = drv.metaObject();
    QVERIFY(mo->indexOfMethod("mountDrive()") >= 0);
    QVERIFY(mo->indexOfMethod("unmountDrive()") >= 0);
    QVERIFY(mo->indexOfMethod("mergeBranch(QString,QString)") >= 0);
    QVERIFY(mo->indexOfMethod("checkoutBranch(QString,QString)") >= 0);
    QVERIFY(mo->indexOfMethod("runGarbageCollect(bool,bool)") >= 0);
    QVERIFY(mo->indexOfMethod("unlockVault(QString)") >= 0);
    QVERIFY(mo->indexOfMethod("lockVault()") >= 0);
    QVERIFY(mo->indexOfMethod("quitDaemon()") >= 0);
    QVERIFY(mo->indexOfMethod("setAutostart(bool)") >= 0);
    QVERIFY(mo->indexOfMethod("raiseWebClientLimit()") >= 0);
    QVERIFY(mo->indexOfProperty("pendingDrafts") >= 0);
    QVERIFY(mo->indexOfProperty("mounted") >= 0);
    QVERIFY(mo->indexOfProperty("hasSavedPersonalSession") >= 0);
    QVERIFY(mo->indexOfMethod("startDriveAutoSetup(QString,int,QString,QString,QString,int,bool,QString,bool,QString,bool,bool)") >= 0);
}

QTEST_MAIN(AuroraCoreTests)
