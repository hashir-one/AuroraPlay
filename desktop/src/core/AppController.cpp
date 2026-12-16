#include "core/AppController.hpp"
#include "core/AppConfigStore.hpp"
#include "core/AuroraApiClient.hpp"
#include "core/DesktopUpdater.hpp"
#include "core/DownloadManager.hpp"
#include "core/LocalFailoverProxy.hpp"
#include "core/VlcLauncher.hpp"

#include <QDesktopServices>
#include <QFile>
#include <QFileInfo>
#include <QUrl>

AppController::AppController(AppConfigStore* config,
                             AuroraApiClient* api,
                             LocalFailoverProxy* proxy,
                             DownloadManager* downloads,
                             VlcLauncher* vlc,
                             DesktopUpdater* updater,
                             QObject* parent)
    : QObject(parent),
      m_config(config),
      m_api(api),
      m_proxy(proxy),
      m_downloads(downloads),
      m_vlc(vlc),
      m_updater(updater) {
    connect(m_api, &AuroraApiClient::serverInfoReceived, this, [this](const QVariantMap& info, const QString& err) {
        if (!err.isEmpty()) return;
        applyServerInfo(info);
    });

    connect(m_api, &AuroraApiClient::syncCompleted, this, [this](int indexed, int duplicates, const QString& err) {
        m_syncingCatalog = false;
        emit busyChanged();
        if (!err.isEmpty()) {
            showToast(QStringLiteral("Sync failed: ") + err);
            return;
        }
        showToast(QStringLiteral("Synced %1 media (%2 skipped)").arg(indexed).arg(duplicates));
        refreshHome();
    });

    connect(m_api, &AuroraApiClient::authSucceeded, this, [this](const QVariantMap&) {
        m_authBusy = false;
        m_authError.clear();
        m_profilePicked = false;
        m_allowAutoSelectProfile = true;
        emit busyChanged();
        emit authErrorChanged();
        emit sessionChanged();
        emit settingsChanged();
        loadProfiles();
    });

    connect(m_api, &AuroraApiClient::authFailed, this, [this](const QString& err) {
        m_authBusy = false;
        m_authError = err;
        emit busyChanged();
        emit authErrorChanged();
    });

    connect(m_api, &AuroraApiClient::profilesReceived, this, [this](const QVariantList& list, bool canChg, const QString& err) {
        if (!err.isEmpty()) {
            if (err.contains(QStringLiteral("unauthorized"), Qt::CaseInsensitive) || err.contains(QStringLiteral("expired"), Qt::CaseInsensitive)) {
                logout();
            }
            return;
        }
        m_profiles = list;
        m_canChangePassword = canChg;
        emit profilesDataChanged();
        syncActiveProfileObject();

        // Auto-select ONLY on fresh login/bootstrap when allowed, never after explicit switchProfileRequest()
        if (m_allowAutoSelectProfile && !m_profilePicked && m_profiles.size() == 1) {
            const QVariantMap only = m_profiles.first().toMap();
            if (!only.value(QStringLiteral("has_pin")).toBool()) {
                selectProfile(only.value(QStringLiteral("id")).toInt(), false);
            }
        }
        emit sessionChanged();
    });

    connect(m_api, &AuroraApiClient::profilePinVerified, this, [this](int profileId, bool ok, const QString& err) {
        if (ok) {
            if (m_config) m_config->setActiveProfileId(profileId);
            m_allowAutoSelectProfile = true;
            m_profilePicked = true;
            syncActiveProfileObject();
            emit sessionChanged();
            refreshHome();
        } else {
            emit pinChallengeRequired(profileId, m_pendingPinProfileName, err.isEmpty() ? QStringLiteral("Incorrect PIN") : err);
        }
    });

    connect(m_api, &AuroraApiClient::profileMutated, this, [this](const QVariantMap&, const QString& err) {
        if (!err.isEmpty()) {
            showToast(err);
            return;
        }
        showToast(QStringLiteral("Profile saved"));
        loadProfiles();
    });

    connect(m_api, &AuroraApiClient::profileDeleted, this, [this](int profileId, const QString& err) {
        if (!err.isEmpty()) {
            showToast(err);
            return;
        }
        if (m_config && m_config->activeProfileId() == profileId) {
            m_config->setActiveProfileId(0);
            m_profilePicked = false;
        }
        showToast(QStringLiteral("Profile removed"));
        loadProfiles();
    });

    connect(m_api, &AuroraApiClient::passwordChanged, this, [this](bool ok, const QString& err) {
        emit passwordChangeResult(ok, err);
        showToast(ok ? QStringLiteral("Password updated cleanly") : err);
    });

    connect(m_api, &AuroraApiClient::homeReceived, this, [this](const QVariantMap& data, const QString& err) {
        m_homeLoading = false;
        emit busyChanged();
        if (!err.isEmpty()) {
            showToast(err);
            return;
        }
        m_liveTvEnabled = data.value(QStringLiteral("live_tv_enabled"), m_liveTvEnabled).toBool();
        m_clusterWorkers = data.value(QStringLiteral("cluster_workers")).toInt();

        QStringList t1, over, mirrors, nodes;
        for (const auto& v : data.value(QStringLiteral("stream_tier1_urls")).toList()) t1 << v.toString();
        for (const auto& v : data.value(QStringLiteral("stream_overflow_urls")).toList()) over << v.toString();
        for (const auto& v : data.value(QStringLiteral("mirror_urls")).toList()) mirrors << v.toString();
        for (const auto& v : data.value(QStringLiteral("cluster_nodes")).toList()) nodes << v.toString();
        m_clusterNodes = nodes.isEmpty() ? mirrors : nodes;

        if (m_proxy) m_proxy->setMirrorNodes(t1, over, mirrors);

        m_featured = data.value(QStringLiteral("featured")).toMap();
        m_continueWatching = data.value(QStringLiteral("continue_watching")).toList();
        m_myList = data.value(QStringLiteral("my_list")).toList();
        m_recentlyAdded = data.value(QStringLiteral("recently_added")).toList();
        m_movies = data.value(QStringLiteral("movies")).toList();
        m_series = data.value(QStringLiteral("series")).toList();
        m_genres.clear();
        for (const auto& g : data.value(QStringLiteral("genres")).toList()) m_genres << g.toString();

        emit homeDataChanged();
    });

    connect(m_api, &AuroraApiClient::catalogReceived, this, [this](const QVariantList& items, int total, int, const QString& err) {
        m_catalogLoading = false;
        emit busyChanged();
        if (!err.isEmpty()) {
            showToast(err);
            return;
        }
        if (m_catalogAppend) {
            m_catalogItems.append(items);
        } else {
            m_catalogItems = items;
        }
        m_catalogTotal = total;
        emit catalogDataChanged();
    });

    connect(m_api, &AuroraApiClient::quickSearchReceived, this, [this](const QVariantList& items, int total, const QString& err) {
        m_quickSearchLoading = false;
        emit busyChanged();
        if (!err.isEmpty()) {
            showToast(err);
            return;
        }
        m_quickSearchItems = items;
        m_quickSearchTotal = total;
        emit quickSearchDataChanged();
    });

    connect(m_api, &AuroraApiClient::titleDetailReceived, this, [this](qint64 titleId, const QVariantMap& detail, const QString& err) {
        if (m_pendingDetailId > 0 && titleId != m_pendingDetailId) {
            return;
        }
        m_detailLoading = false;
        emit busyChanged();
        if (!err.isEmpty()) {
            showToast(err);
            return;
        }
        m_currentDetail = detail;
        emit detailDataChanged();
    });

    connect(m_api, &AuroraApiClient::watchlistUpdated, this, [this](qint64 titleId, bool inList, const QString& err) {
        if (!err.isEmpty()) {
            showToast(err);
            return;
        }
        auto patchFlag = [titleId, inList](QVariantList list) {
            for (int i = 0; i < list.size(); ++i) {
                QVariantMap m = list.at(i).toMap();
                if (m.value(QStringLiteral("id")).toLongLong() == titleId) {
                    m.insert(QStringLiteral("in_my_list"), inList);
                    list[i] = m;
                }
            }
            return list;
        };
        if (m_featured.value(QStringLiteral("id")).toLongLong() == titleId) {
            m_featured.insert(QStringLiteral("in_my_list"), inList);
        }
        m_continueWatching = patchFlag(m_continueWatching);
        m_recentlyAdded = patchFlag(m_recentlyAdded);
        m_movies = patchFlag(m_movies);
        m_series = patchFlag(m_series);
        m_myList = patchFlag(m_myList);
        emit homeDataChanged();

        if (m_currentDetail.value(QStringLiteral("title")).toMap().value(QStringLiteral("id")).toLongLong() == titleId) {
            QVariantMap t = m_currentDetail.value(QStringLiteral("title")).toMap();
            t.insert(QStringLiteral("in_my_list"), inList);
            m_currentDetail.insert(QStringLiteral("title"), t);
            emit detailDataChanged();
        }
        showToast(inList ? QStringLiteral("Added to My List") : QStringLiteral("Removed from My List"));
        refreshHome();
    });

    connect(m_api, &AuroraApiClient::progressDeleted, this, [this](qint64, const QString& err) {
        if (!err.isEmpty()) {
            showToast(err);
            return;
        }
        showToast(QStringLiteral("Removed from Continue Watching"));
        refreshHome();
    });

    connect(m_api, &AuroraApiClient::liveFiltersReceived, this, [this](const QVariantMap& filters, const QString& err) {
        if (!err.isEmpty()) return;
        m_liveCategories = filters.value(QStringLiteral("categories")).toList();
        m_liveCountries = filters.value(QStringLiteral("countries")).toList();
        emit liveFiltersDataChanged();
    });

    connect(m_api, &AuroraApiClient::liveChannelsReceived, this, [this](const QVariantList& items, int total, int, bool hasMore, bool enabled, const QString& err) {
        m_liveLoading = false;
        emit busyChanged();
        if (!err.isEmpty()) {
            showToast(err);
            return;
        }
        m_liveTvEnabled = enabled;
        if (m_liveAppend) {
            m_liveChannels.append(items);
        } else {
            m_liveChannels = items;
        }
        m_liveTotal = total;
        m_liveHasMore = hasMore;
        emit liveChannelsDataChanged();
    });

    connect(m_api, &AuroraApiClient::liveFavoriteUpdated, this, [this](const QString& channelId, bool isFav, const QString& err) {
        if (!err.isEmpty()) {
            showToast(err);
            return;
        }
        for (int i = 0; i < m_liveChannels.size(); ++i) {
            QVariantMap ch = m_liveChannels[i].toMap();
            if (ch.value(QStringLiteral("channel_id")).toString() == channelId) {
                ch.insert(QStringLiteral("is_favorite"), isFav);
                m_liveChannels[i] = ch;
                break;
            }
        }
        emit liveChannelsDataChanged();
        showToast(isFav ? QStringLiteral("Added channel to Favorites") : QStringLiteral("Removed from Favorites"));
    });

    if (m_downloads) {
        connect(m_downloads, &DownloadManager::downloadCompleted, this, [this](const QString&, const QString& localPath) {
            showToast(QStringLiteral("Download ready offline: %1").arg(QFileInfo(localPath).fileName()));
        });
    }
}

bool AppController::authenticated() const { return m_config && !m_config->authToken().isEmpty(); }
bool AppController::profileSelected() const { return authenticated() && m_profilePicked; }
QString AppController::serverUrl() const { return m_config ? m_config->serverUrl() : QStringLiteral("https://oracle.hxdev.in"); }
QString AppController::username() const { return m_config ? m_config->username() : QString(); }
QString AppController::displayName() const { return m_config ? m_config->displayName() : QString(); }
QString AppController::brandName() const { return m_config ? m_config->brandName() : QStringLiteral("AuroraPlay"); }
QString AppController::themeMode() const { return m_config ? m_config->themeMode() : QStringLiteral("light"); }
bool AppController::isDark() const { return themeMode() == QStringLiteral("dark"); }
QString AppController::downloadDir() const { return m_config ? m_config->downloadDir() : QString(); }
QString AppController::playerEngine() const { return m_config ? m_config->playerEngine() : QStringLiteral("mpv"); }
double AppController::volume() const { return m_config ? m_config->volume() : 100.0; }

void AppController::setVolume(double v) {
    if (m_config) {
        m_config->setVolume(v);
        emit settingsChanged();
    }
}

void AppController::bootstrap() {
    qInfo("[App] Bootstrap server=%s auth=%d profileId=%d",
          qPrintable(serverUrl()),
          authenticated() ? 1 : 0,
          m_config ? m_config->activeProfileId() : 0);
    if (m_proxy) m_proxy->start();
    if (m_api) m_api->fetchServerInfo();
    if (authenticated()) {
        m_allowAutoSelectProfile = true;
        loadProfiles();
        if (m_config->activeProfileId() > 0) {
            // Re-validate session & fetch profiles; home starts cleanly once profile verified
            refreshHome();
        }
    }
}

void AppController::login(const QString& username, const QString& password) {
    m_authBusy = true;
    m_authError.clear();
    emit busyChanged();
    emit authErrorChanged();
    m_api->login(username, password);
}

void AppController::registerAccount(const QString& username, const QString& password, const QString& displayName) {
    m_authBusy = true;
    m_authError.clear();
    emit busyChanged();
    emit authErrorChanged();
    m_api->registerAccount(username, password, displayName);
}

void AppController::clearAuthError() {
    if (!m_authError.isEmpty()) {
        m_authError.clear();
        emit authErrorChanged();
    }
}

void AppController::syncCatalogFromServer() {
    if (!authenticated() || m_syncingCatalog) return;
    m_syncingCatalog = true;
    emit busyChanged();
    m_api->triggerSync(false);
}

void AppController::logout() {
    if (m_config) m_config->clearSession();
    m_profilePicked = false;
    m_allowAutoSelectProfile = true;
    m_profiles.clear();
    m_activeProfile.clear();
    m_featured.clear();
    m_continueWatching.clear();
    m_myList.clear();
    m_recentlyAdded.clear();
    m_movies.clear();
    m_series.clear();
    m_catalogItems.clear();
    m_catalogTotal = 0;
    m_quickSearchItems.clear();
    m_quickSearchTotal = 0;
    m_currentDetail.clear();
    emit sessionChanged();
    emit homeDataChanged();
    emit catalogDataChanged();
    emit quickSearchDataChanged();
    emit detailDataChanged();
}

void AppController::toggleTheme() {
    setThemeMode(isDark() ? QStringLiteral("light") : QStringLiteral("dark"));
}

void AppController::setThemeMode(const QString& mode) {
    if (m_config) {
        m_config->setThemeMode(mode);
        emit settingsChanged();
    }
}

void AppController::setDownloadDir(const QString& dir) {
    if (m_config) {
        m_config->setDownloadDir(dir);
        emit settingsChanged();
    }
}

void AppController::setPlayerEngine(const QString& engine) {
    if (m_config) {
        m_config->setPlayerEngine(engine);
        emit settingsChanged();
    }
}

void AppController::switchProfileRequest() {
    m_allowAutoSelectProfile = false;
    m_profilePicked = false;
    emit sessionChanged();
    loadProfiles();
}

void AppController::cancelProfileSwitch() {
    if (!authenticated()) return;
    if (m_activeProfile.value(QStringLiteral("id")).toInt() > 0) {
        m_allowAutoSelectProfile = true;
        m_profilePicked = true;
        emit sessionChanged();
    }
}

void AppController::loadProfiles() {
    if (authenticated()) m_api->fetchProfiles();
}

void AppController::selectProfile(int profileId, bool hasPin, const QString& pin) {
    QString pName = QStringLiteral("Profile");
    for (const QVariant& pv : m_profiles) {
        const QVariantMap pm = pv.toMap();
        if (pm.value(QStringLiteral("id")).toInt() == profileId) {
            pName = pm.value(QStringLiteral("name")).toString();
            break;
        }
    }
    if (hasPin) {
        m_pendingPinProfileId = profileId;
        m_pendingPinProfileName = pName;
        if (pin.trimmed().isEmpty()) {
            emit pinChallengeRequired(profileId, pName, QString());
            return;
        }
        m_api->verifyProfilePin(profileId, pin);
        return;
    }
    if (m_config) m_config->setActiveProfileId(profileId);
    m_allowAutoSelectProfile = true;
    m_profilePicked = true;
    syncActiveProfileObject();
    emit sessionChanged();
    refreshHome();
}

void AppController::syncActiveProfileObject() {
    const int curId = m_config ? m_config->activeProfileId() : 0;
    QVariantMap matched;
    for (const QVariant& pv : m_profiles) {
        const QVariantMap pm = pv.toMap();
        if (pm.value(QStringLiteral("id")).toInt() == curId) {
            matched = pm;
            break;
        }
    }
    if (matched.isEmpty() && !m_profiles.isEmpty()) {
        matched = m_profiles.first().toMap();
    }
    m_activeProfile = matched;
    if (m_allowAutoSelectProfile && !m_activeProfile.isEmpty() && m_config && m_config->activeProfileId() == m_activeProfile.value(QStringLiteral("id")).toInt() && !m_activeProfile.value(QStringLiteral("has_pin")).toBool()) {
        m_profilePicked = true;
    }
}

void AppController::createProfile(const QString& name, const QString& avatarId, const QString& pin, bool isKids) {
    m_api->createProfile(name, avatarId, pin, isKids);
}

void AppController::updateProfile(int profileId, const QString& name, const QString& avatarId, const QString& pin, bool clearPin, bool isKids) {
    m_api->updateProfile(profileId, name, avatarId, pin, clearPin, isKids);
}

void AppController::deleteProfile(int profileId) {
    m_api->deleteProfile(profileId);
}

void AppController::changePassword(const QString& currentPassword, const QString& newPassword) {
    m_api->changePassword(currentPassword, newPassword);
}

void AppController::refreshHome() {
    if (!authenticated()) return;
    m_homeLoading = true;
    emit busyChanged();
    m_api->fetchHome();
}

void AppController::searchCatalog(const QString& query, const QString& mediaType, const QString& genre, int limit, int offset, bool append) {
    m_catalogAppend = append;
    m_catalogLoading = true;
    emit busyChanged();
    m_api->searchCatalog(query, mediaType, genre, limit, offset);
}

void AppController::quickSearch(const QString& query, int limit) {
    const QString trimmed = query.trimmed();
    if (trimmed.isEmpty()) {
        clearQuickSearch();
        return;
    }
    m_quickSearchLoading = true;
    emit busyChanged();
    m_api->quickSearchCatalog(trimmed, limit);
}

void AppController::clearQuickSearch() {
    const bool changed = !m_quickSearchItems.isEmpty() || m_quickSearchTotal != 0;
    m_quickSearchLoading = false;
    m_quickSearchItems.clear();
    m_quickSearchTotal = 0;
    // Also bump client sequence via empty call only if something might be in flight
    if (m_api) m_api->quickSearchCatalog(QString(), 1);
    emit busyChanged();
    if (changed) emit quickSearchDataChanged();
}

void AppController::openTitleDetail(qint64 titleId) {
    m_pendingDetailId = titleId;
    const qint64 loadedId = m_currentDetail.value(QStringLiteral("title")).toMap().value(QStringLiteral("id")).toLongLong();
    if (loadedId != titleId && !m_currentDetail.isEmpty()) {
        m_currentDetail.clear();
        emit detailDataChanged();
    }
    m_detailLoading = true;
    emit busyChanged();
    m_api->fetchTitleDetail(titleId);
}

bool AppController::playTitleQuick(const QVariantMap& titleObj) {
    const QString streamUrl = titleObj.value(QStringLiteral("best_stream_url")).toString().trimmed();
    if (streamUrl.isEmpty()) {
        return false;
    }
    const qint64 titleId = titleObj.value(QStringLiteral("id")).toLongLong();
    const int msgId = titleObj.value(QStringLiteral("best_msg_id")).toInt();
    const QString title = titleObj.value(QStringLiteral("title")).toString().isEmpty()
                              ? QStringLiteral("AuroraPlay")
                              : titleObj.value(QStringLiteral("title")).toString();
    const QString qualityLabel = titleObj.value(QStringLiteral("best_quality_label")).toString();
    const QString fileName = titleObj.value(QStringLiteral("best_file_name")).toString().isEmpty()
                                 ? QStringLiteral("video.mkv")
                                 : titleObj.value(QStringLiteral("best_file_name")).toString();
    playMedia(
        titleId,
        msgId,
        title,
        qualityLabel,
        streamUrl,
        titleObj.value(QStringLiteral("best_download_url")).toString(),
        fileName,
        qualityLabel,
        titleObj.value(QStringLiteral("card_image")).toString(),
        titleObj.value(QStringLiteral("resume_position_ms")).toDouble() / 1000.0);
    return true;
}

void AppController::toggleWatchlist(qint64 titleId, bool currentlyInList) {
    m_api->setWatchlist(titleId, !currentlyInList);
}

void AppController::removeContinueWatching(qint64 titleId) {
    m_api->deleteProgress(titleId);
}

void AppController::playMedia(qint64 titleId, int msgId, const QString& title, const QString& subtitleText,
                              const QString& streamUrl, const QString& downloadUrl, const QString& fileName,
                              const QString& qualityLabel, const QString& posterUrl, double resumeSec,
                              const QVariantList& subtitleTracks, const QVariantMap& nextEpisode) {
    QString effectiveUrl;
    bool isOffline = false;
    if (m_downloads && titleId > 0) {
        const QString offlinePath = m_downloads->completedPathForTitle(titleId, msgId);
        if (!offlinePath.isEmpty() && m_proxy) {
            effectiveUrl = m_proxy->registerOfflineFile(offlinePath);
            isOffline = true;
        }
    }
    if (effectiveUrl.isEmpty()) {
        if (m_proxy) {
            effectiveUrl = m_proxy->registerStream(streamUrl, {}, fileName);
        } else {
            effectiveUrl = streamUrl;
        }
    }

    QVariantMap pb;
    pb.insert(QStringLiteral("title_id"), titleId);
    pb.insert(QStringLiteral("msg_id"), msgId);
    pb.insert(QStringLiteral("title"), title);
    pb.insert(QStringLiteral("subtitle"), subtitleText);
    pb.insert(QStringLiteral("raw_stream_url"), streamUrl);
    pb.insert(QStringLiteral("download_url"), downloadUrl);
    pb.insert(QStringLiteral("playback_url"), effectiveUrl);
    pb.insert(QStringLiteral("file_name"), fileName);
    pb.insert(QStringLiteral("quality_label"), qualityLabel);
    pb.insert(QStringLiteral("poster_url"), posterUrl);
    pb.insert(QStringLiteral("resume_sec"), resumeSec);
    pb.insert(QStringLiteral("subtitles"), subtitleTracks);
    pb.insert(QStringLiteral("next_episode"), nextEpisode);
    pb.insert(QStringLiteral("is_live"), false);
    pb.insert(QStringLiteral("is_offline"), isOffline);

    m_currentPlayback = pb;
    emit playbackChanged();

    if (playerEngine() == QStringLiteral("vlc") && m_vlc && m_vlc->available()) {
        m_vlc->openUrl(effectiveUrl, title);
        showToast(QStringLiteral("Opened \"%1\" in VLC Player").arg(title));
        return;
    }
    emit theaterRequested(pb);
}

void AppController::playOfflineFile(const QString& downloadId) {
    if (!m_downloads) return;
    for (const QVariant& itemVar : m_downloads->items()) {
        const QVariantMap item = itemVar.toMap();
        if (item.value(QStringLiteral("id")).toString() == downloadId) {
            const QString localPath = item.value(QStringLiteral("local_path")).toString();
            if (!QFile::exists(localPath)) {
                showToast(QStringLiteral("Offline file missing from disk"));
                return;
            }
            const QString localUrl = m_proxy ? m_proxy->registerOfflineFile(localPath) : QUrl::fromLocalFile(localPath).toString();
            QVariantMap pb;
            pb.insert(QStringLiteral("title_id"), item.value(QStringLiteral("title_id")));
            pb.insert(QStringLiteral("msg_id"), item.value(QStringLiteral("msg_id")));
            pb.insert(QStringLiteral("title"), item.value(QStringLiteral("title")));
            pb.insert(QStringLiteral("subtitle"), QStringLiteral("Offline • ") + item.value(QStringLiteral("quality_label")).toString());
            pb.insert(QStringLiteral("playback_url"), localUrl);
            pb.insert(QStringLiteral("file_name"), item.value(QStringLiteral("file_name")));
            pb.insert(QStringLiteral("quality_label"), item.value(QStringLiteral("quality_label")));
            pb.insert(QStringLiteral("poster_url"), item.value(QStringLiteral("poster_url")));
            pb.insert(QStringLiteral("resume_sec"), 0.0);
            pb.insert(QStringLiteral("is_live"), false);
            pb.insert(QStringLiteral("is_offline"), true);
            m_currentPlayback = pb;
            emit playbackChanged();
            emit theaterRequested(pb);
            return;
        }
    }
}

void AppController::openCurrentInVlc() {
    if (m_currentPlayback.isEmpty()) return;
    openUrlInVlc(m_currentPlayback.value(QStringLiteral("playback_url")).toString(),
                 m_currentPlayback.value(QStringLiteral("title")).toString());
}

void AppController::openUrlInVlc(const QString& url, const QString& title) {
    if (!m_vlc || !m_vlc->available()) {
        showToast(QStringLiteral("VLC Media Player not detected on this PC"));
        return;
    }
    if (m_vlc->openUrl(url, title)) {
        showToast(QStringLiteral("Launched in VLC Player"));
    } else {
        showToast(QStringLiteral("Failed launching VLC Player"));
    }
}

void AppController::switchMirrorAndReload(double currentPositionSec) {
    if (!m_proxy || m_currentPlayback.isEmpty()) return;
    if (m_currentPlayback.value(QStringLiteral("is_offline")).toBool() || m_currentPlayback.value(QStringLiteral("is_live")).toBool()) return;
    const QString nextHost = m_proxy->switchToNextMirror();
    const QString freshProxyUrl = m_proxy->registerStream(
        m_currentPlayback.value(QStringLiteral("raw_stream_url")).toString(),
        {},
        m_currentPlayback.value(QStringLiteral("file_name")).toString());
    m_currentPlayback.insert(QStringLiteral("playback_url"), freshProxyUrl);
    m_currentPlayback.insert(QStringLiteral("resume_sec"), currentPositionSec);
    emit playbackChanged();
    emit theaterRequested(m_currentPlayback);
    showToast(QStringLiteral("Switched worker mirror to %1").arg(nextHost));
}

void AppController::reportProgress(qint64 positionMs, qint64 durationMs) {
    if (m_currentPlayback.value(QStringLiteral("is_live")).toBool()) return;
    const qint64 tid = m_currentPlayback.value(QStringLiteral("title_id")).toLongLong();
    const int mid = m_currentPlayback.value(QStringLiteral("msg_id")).toInt();
    if (tid > 0 && mid > 0 && m_api) {
        m_api->saveProgress(tid, mid, positionMs, durationMs);
    }
}

void AppController::enqueueDownload(qint64 titleId, int msgId, const QString& title, const QString& fileName,
                                    const QString& qualityLabel, const QString& posterUrl, const QString& downloadUrl) {
    if (!m_downloads) return;
    m_downloads->enqueue(titleId, msgId, title, fileName, qualityLabel, posterUrl, downloadUrl);
    showToast(QStringLiteral("Added \"%1\" to Downloads").arg(title));
}

void AppController::loadLiveFilters() {
    if (authenticated() && profileSelected()) m_api->fetchLiveFilters();
}

void AppController::loadLiveChannels(const QString& category, const QString& country, const QString& query, bool favoritesOnly, int offset, bool append) {
    if (!authenticated() || !profileSelected()) return;
    m_liveAppend = append;
    m_liveLoading = true;
    emit busyChanged();
    m_api->fetchLiveChannels(category, country, query, favoritesOnly, true, 60, offset);
}

void AppController::toggleLiveFavorite(const QString& channelId, bool currentlyFav) {
    m_api->setLiveFavorite(channelId, !currentlyFav);
}

void AppController::playLiveChannel(const QVariantMap& channel, int streamIndex) {
    const QVariantList streams = channel.value(QStringLiteral("streams")).toList();
    if (streams.isEmpty()) {
        showToast(QStringLiteral("No stream URL available for this channel"));
        return;
    }
    const int idx = qBound(0, streamIndex, streams.size() - 1);
    const QVariantMap sObj = streams.at(idx).toMap();
    const QString url = sObj.value(QStringLiteral("url")).toString().trimmed();
    const QString chName = channel.value(QStringLiteral("name")).toString();

    QVariantMap pb;
    pb.insert(QStringLiteral("title_id"), 0);
    pb.insert(QStringLiteral("msg_id"), 0);
    pb.insert(QStringLiteral("title"), chName);
    QString streamQuality = sObj.value(QStringLiteral("quality")).toString().trimmed();
    if (streamQuality.isEmpty()) streamQuality = QStringLiteral("Stream");
    pb.insert(QStringLiteral("subtitle"), QStringLiteral("Live TV • ") + streamQuality);
    pb.insert(QStringLiteral("playback_url"), url);
    pb.insert(QStringLiteral("poster_url"), channel.value(QStringLiteral("logo_url")).toString());
    pb.insert(QStringLiteral("user_agent"), sObj.value(QStringLiteral("user_agent")).toString());
    pb.insert(QStringLiteral("referrer"), sObj.value(QStringLiteral("referrer")).toString());
    pb.insert(QStringLiteral("live_streams"), streams);
    pb.insert(QStringLiteral("live_channel"), channel);
    pb.insert(QStringLiteral("active_stream_index"), idx);
    pb.insert(QStringLiteral("resume_sec"), 0.0);
    pb.insert(QStringLiteral("is_live"), true);
    pb.insert(QStringLiteral("is_offline"), false);

    m_currentPlayback = pb;
    emit playbackChanged();

    if (playerEngine() == QStringLiteral("vlc") && m_vlc && m_vlc->available()) {
        m_vlc->openUrl(url, chName);
        showToast(QStringLiteral("Opened %1 in VLC Player").arg(chName));
        return;
    }
    emit theaterRequested(pb);
}

QString AppController::thumbSource(const QString& url) const {
    const QString u = url.trimmed();
    if (u.isEmpty()) return {};
    return QStringLiteral("image://thumb/") + QString::fromUtf8(QUrl::toPercentEncoding(u));
}

QString AppController::formatBytes(double bytes) const {
    if (bytes <= 0.0) return QStringLiteral("0 B");
    static const char* units[] = {"B", "KB", "MB", "GB", "TB"};
    int u = 0;
    while (bytes >= 1024.0 && u < 4) {
        bytes /= 1024.0;
        ++u;
    }
    return QStringLiteral("%1 %2").arg(bytes, 0, 'f', u >= 2 ? 1 : 0).arg(QLatin1String(units[u]));
}

QString AppController::formatDuration(double seconds) const {
    if (seconds <= 0.0) return QStringLiteral("0:00");
    const qint64 tot = static_cast<qint64>(seconds);
    const qint64 h = tot / 3600;
    const qint64 m = (tot % 3600) / 60;
    const qint64 s = tot % 60;
    if (h > 0) {
        return QStringLiteral("%1:%2:%3").arg(h).arg(m, 2, 10, QChar('0')).arg(s, 2, 10, QChar('0'));
    }
    return QStringLiteral("%1:%2").arg(m).arg(s, 2, 10, QChar('0'));
}

void AppController::applyServerInfo(const QVariantMap& info) {
    m_authError.clear();
    emit authErrorChanged();
    m_signupEnabled = info.value(QStringLiteral("signup_enabled"), true).toBool();
    m_liveTvEnabled = info.value(QStringLiteral("live_tv_enabled"), true).toBool();
    m_musicEnabled = info.value(QStringLiteral("music_enabled"), true).toBool();

    QString resolvedMusicUrl = AppConfigStore::musicPlatformUrl();
    const QString rawMusicUrl = info.value(QStringLiteral("music_url")).toString().trimmed();
    if (!rawMusicUrl.isEmpty()) {
        if (rawMusicUrl.startsWith('/')) {
            resolvedMusicUrl = AppConfigStore::fixedPublicWebUrl() + rawMusicUrl;
        } else {
            const QUrl u(rawMusicUrl);
            if (u.isValid() && !u.host().isEmpty() &&
                (u.scheme().compare(QStringLiteral("https"), Qt::CaseInsensitive) == 0 ||
                 u.scheme().compare(QStringLiteral("http"), Qt::CaseInsensitive) == 0)) {
                resolvedMusicUrl = rawMusicUrl;
            }
        }
    } else {
        QString pubUrl = info.value(QStringLiteral("public_url")).toString().trimmed();
        while (pubUrl.endsWith('/')) pubUrl.chop(1);
        const QUrl pu(pubUrl);
        if (!pubUrl.isEmpty() && pu.isValid() && !pu.host().isEmpty() &&
            (pu.scheme().compare(QStringLiteral("https"), Qt::CaseInsensitive) == 0 ||
             pu.scheme().compare(QStringLiteral("http"), Qt::CaseInsensitive) == 0)) {
            resolvedMusicUrl = pubUrl + QStringLiteral("/music/");
        }
    }
    m_musicWebUrl = resolvedMusicUrl;

    const QString brand = info.value(QStringLiteral("brand_name")).toString().trimmed();
    if (!brand.isEmpty() && m_config) {
        m_config->setBrandName(brand);
        emit settingsChanged();
    }
    if (m_updater) m_updater->applyFromAppInfo(info);
    emit serverInfoChanged();
    emit homeDataChanged();
}

void AppController::showToast(const QString& message) {
    m_toastMessage = message;
    emit toastChanged();
}

void AppController::openMusicPlatform() {
    if (!m_musicEnabled) {
        showToast(QStringLiteral("Aurora Music is currently disabled on this cluster"));
        return;
    }
    const QString target = m_musicWebUrl.trimmed().isEmpty()
                               ? AppConfigStore::musicPlatformUrl()
                               : m_musicWebUrl.trimmed();
    openExternalUrl(target);
    showToast(QStringLiteral("Opening Aurora Music Studio in your browser..."));
}

void AppController::openExternalUrl(const QString& url) const {
    const QUrl u(url.trimmed());
    if (u.isValid()) QDesktopServices::openUrl(u);
}

QString AppController::urlToLocalPath(const QUrl& url) const {
    return url.toLocalFile();
}
