#include "core/AppController.hpp"
#include "core/AppConfigStore.hpp"
#include "core/AuroraApiClient.hpp"
#include "core/DesktopUpdater.hpp"
#include "core/DownloadManager.hpp"
#include "core/LocalFailoverProxy.hpp"
#include "core/VlcLauncher.hpp"

#include <QDateTime>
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
    if (m_proxy && m_config) {
        m_proxy->setClusterMode(m_config->multiServerMode());
    }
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
        if (!authenticated()) return;
        if (!err.isEmpty()) {
            if (err.contains(QStringLiteral("unauthorized"), Qt::CaseInsensitive) || err.contains(QStringLiteral("expired"), Qt::CaseInsensitive)) {
                logout();
            }
            return;
        }
        const bool wasPicked = m_profilePicked;
        m_profiles = list;
        m_canChangePassword = canChg;
        emit profilesDataChanged();
        syncActiveProfileObject();

        // Auto-select ONLY on fresh login/bootstrap when allowed, never after explicit switchProfileRequest()
        if (m_allowAutoSelectProfile && !m_profilePicked && m_pendingPinProfileId <= 0 && m_profiles.size() == 1) {
            const QVariantMap only = m_profiles.first().toMap();
            if (!only.value(QStringLiteral("has_pin")).toBool()) {
                selectProfile(only.value(QStringLiteral("id")).toInt(), false);
                return;
            }
        }
        emit sessionChanged();
        if (!wasPicked && m_profilePicked) {
            refreshHome();
        }
    });

    connect(m_api, &AuroraApiClient::profilePinVerified, this, [this](int profileId, bool ok, const QString& err) {
        if (ok) {
            const int prevPid = m_config ? m_config->activeProfileId() : 0;
            m_pendingPinProfileId = 0;
            m_pendingPinProfileName.clear();
            if (m_config) m_config->setActiveProfileId(profileId);
            if (prevPid > 0 && prevPid != profileId) {
                clearProfileScopedData();
            }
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
        if (!authenticated() || !profileSelected()) {
            return;
        }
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
        const bool isPartyLaunch = (!m_pendingPartyLaunch.isEmpty() &&
                                    m_pendingPartyLaunch.value(QStringLiteral("title_id")).toLongLong() == titleId);
        const bool isEpisodeHydration = (m_pendingEpisodeHydrationTitleId == titleId &&
                                         m_currentPlayback.value(QStringLiteral("title_id")).toLongLong() == titleId);
        if (!isPartyLaunch && !isEpisodeHydration && m_pendingDetailId > 0 && titleId != m_pendingDetailId) {
            return;
        }
        if (!isEpisodeHydration || m_pendingDetailId == titleId) {
            m_detailLoading = false;
            emit busyChanged();
        }
        if (!err.isEmpty()) {
            if (isEpisodeHydration) {
                m_pendingEpisodeHydrationTitleId = 0;
            }
            if (isPartyLaunch) {
                const QVariantMap room = m_pendingPartyLaunch;
                m_pendingPartyLaunch.clear();
                if (!room.value(QStringLiteral("stream_url")).toString().trimmed().isEmpty()) {
                    launchPartyMediaDirect(room);
                    return;
                }
            }
            if (!isEpisodeHydration || m_pendingDetailId == titleId) {
                showToast(err);
            }
            return;
        }

        QStringList t1, over, mirrors;
        for (const auto& v : detail.value(QStringLiteral("stream_tier1_urls")).toList()) {
            const QString s = v.toString().trimmed();
            if (!s.isEmpty()) t1 << s;
        }
        for (const auto& v : detail.value(QStringLiteral("stream_overflow_urls")).toList()) {
            const QString s = v.toString().trimmed();
            if (!s.isEmpty()) over << s;
        }
        for (const auto& v : detail.value(QStringLiteral("mirror_urls")).toList()) {
            const QString s = v.toString().trimmed();
            if (!s.isEmpty()) mirrors << s;
        }
        if (m_proxy && (!t1.isEmpty() || !over.isEmpty() || !mirrors.isEmpty())) {
            m_proxy->setMirrorNodes(t1, over, mirrors);
        }

        if (m_pendingDetailId == 0 || m_pendingDetailId == titleId || isPartyLaunch) {
            m_currentDetail = detail;
            emit detailDataChanged();
        }

        // Hydrate missing episode list / next_episode when resumed directly from Continue Watching
        if (m_currentPlayback.value(QStringLiteral("title_id")).toLongLong() == titleId &&
            !m_currentPlayback.value(QStringLiteral("is_live")).toBool()) {
            const bool wasMissingEps = m_currentPlayback.value(QStringLiteral("episodes")).toList().isEmpty();
            const bool wasMissingNext = m_currentPlayback.value(QStringLiteral("next_episode")).toMap().isEmpty();
            if (isEpisodeHydration || wasMissingEps || wasMissingNext) {
                const int curMsgId = m_currentPlayback.value(QStringLiteral("msg_id")).toInt();
                QVariantList hydratedEps;
                QVariantMap hydratedNext;
                QVariantMap hydratedCur;
                buildEpisodeContextFromDetail(detail, curMsgId, &hydratedEps, &hydratedNext, &hydratedCur);
                if (!hydratedEps.isEmpty()) {
                    m_currentPlayback.insert(QStringLiteral("episodes"), hydratedEps);
                    if (wasMissingNext && !hydratedNext.isEmpty()) {
                        m_currentPlayback.insert(QStringLiteral("next_episode"), hydratedNext);
                    }
                    const QString curSub = m_currentPlayback.value(QStringLiteral("subtitle")).toString();
                    if (!hydratedCur.isEmpty() && !curSub.contains(QRegularExpression(QStringLiteral("S\\d{2}E\\d{2}")))) {
                        const int sNum = hydratedCur.value(QStringLiteral("season")).toInt();
                        const int eNum = hydratedCur.value(QStringLiteral("episode")).toInt();
                        const QString ql = m_currentPlayback.value(QStringLiteral("quality_label")).toString();
                        if (sNum > 0 && eNum > 0) {
                            const QString epSub = QStringLiteral("S%1E%2").arg(sNum, 2, 10, QChar('0')).arg(eNum, 2, 10, QChar('0')) +
                                                  (ql.isEmpty() ? QString() : QStringLiteral(" \u2022 ") + ql);
                            m_currentPlayback.insert(QStringLiteral("subtitle"), epSub);
                        }
                    }
                    emit playbackChanged();
                }
            }
            if (isEpisodeHydration) {
                m_pendingEpisodeHydrationTitleId = 0;
            }
        }

        if (isPartyLaunch) {
            const QVariantMap room = m_pendingPartyLaunch;
            m_pendingPartyLaunch.clear();
            m_pendingDetailId = titleId;
            launchPendingPartyFromDetail(titleId, detail, room);
        }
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

    connect(m_api, &AuroraApiClient::liveEpgReceived, this, [this](const QString&, const QVariantMap& epgData, const QString& err) {
        if (!err.isEmpty()) return;
        m_liveEpgData = epgData;
        emit liveEpgDataChanged();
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

    m_music = new MusicController(m_config, m_api, this);
    connect(m_music, &MusicController::toastRequested, this, &AppController::showToast);
    connect(m_music, &MusicController::musicPlaybackStarted, this, &AppController::pauseVideoForMusic);

    m_personal = new PersonalChannelController(m_config, m_api, this);
    connect(m_personal, &PersonalChannelController::toastRequested, this, &AppController::showToast);

    m_drive = new DriveController(m_config, this);
    connect(m_drive, &DriveController::toastRequested, this, &AppController::showToast);
    if (m_config && m_config->driveEnabled()) {
        m_drive->ensureDaemonAttached();
    }

    m_sync = new RealtimeSyncClient(m_config, m_api, this);
    connect(m_sync, &RealtimeSyncClient::toastRequested, this, &AppController::showToast);
    connect(m_sync, &RealtimeSyncClient::partyRemoteSync, this, &AppController::theaterRemoteSyncRequested);
    connect(m_sync, &RealtimeSyncClient::partyLaunchMediaRequested, this, &AppController::launchPartyMedia);

    connect(this, &AppController::sessionChanged, this, [this]() {
        const bool sessionActive = authenticated() && profileSelected();
        if (m_music) {
            const int activePid = (sessionActive && m_config) ? m_config->activeProfileId() : 0;
            m_music->handleSessionState(sessionActive, sessionActive ? username() : QString(), activePid);
        }
        if (m_personal && sessionActive) {
            m_personal->refreshStatus();
        }
        if (m_drive && sessionActive && m_config && m_config->driveEnabled()) {
            m_drive->ensureDaemonAttached();
        }
        if (m_sync) {
            if (sessionActive) m_sync->startHandoffMonitor();
            else m_sync->stopHandoffMonitor();
        }
    });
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
QString AppController::multiServerMode() const { return m_config ? m_config->multiServerMode() : QStringLiteral("balanced"); }
double AppController::volume() const { return m_config ? m_config->volume() : 100.0; }
QString AppController::prefAudioLang() const { return m_config ? m_config->prefAudioLang() : QString(); }
QString AppController::prefSubtitleLang() const { return m_config ? m_config->prefSubtitleLang() : QString(); }

void AppController::setVolume(double v) {
    if (m_config) {
        m_config->setVolume(v);
        emit settingsChanged();
    }
}

void AppController::setPrefAudioLang(const QString& lang) {
    if (m_config) {
        m_config->setPrefAudioLang(lang);
        emit settingsChanged();
    }
}

void AppController::setPrefSubtitleLang(const QString& lang) {
    if (m_config) {
        m_config->setPrefSubtitleLang(lang);
        emit settingsChanged();
    }
}

void AppController::bootstrap() {
    qInfo("[App] Bootstrap server=%s auth=%d profileId=%d",
          qPrintable(serverUrl()),
          authenticated() ? 1 : 0,
          m_config ? m_config->activeProfileId() : 0);
    if (m_proxy) {
        if (m_config) m_proxy->setClusterMode(m_config->multiServerMode());
        m_proxy->start();
    }
    if (m_api) m_api->fetchServerInfo();
    if (authenticated()) {
        m_allowAutoSelectProfile = true;
        loadProfiles();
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

void AppController::clearProfileScopedData() {
    if (m_sync) m_sync->leaveWatchParty();
    m_featured.clear();
    m_continueWatching.clear();
    m_myList.clear();
    m_recentlyAdded.clear();
    m_movies.clear();
    m_series.clear();
    m_genres.clear();
    m_catalogItems.clear();
    m_catalogTotal = 0;
    m_quickSearchItems.clear();
    m_quickSearchTotal = 0;
    m_pendingDetailId = 0;
    m_pendingPartyLaunch.clear();
    m_pendingPartyLaunchAtMs = 0;
    m_currentDetail.clear();
    m_liveCategories.clear();
    m_liveCountries.clear();
    m_liveChannels.clear();
    m_liveTotal = 0;
    m_liveHasMore = false;
    m_liveEpgData.clear();
    m_prebufferedNextEpKey.clear();
    m_currentPlayback.clear();
    m_homeLoading = false;
    m_catalogLoading = false;
    m_quickSearchLoading = false;
    m_detailLoading = false;
    m_liveLoading = false;
    m_syncingCatalog = false;
    emit busyChanged();
    emit homeDataChanged();
    emit catalogDataChanged();
    emit quickSearchDataChanged();
    emit detailDataChanged();
    emit liveFiltersDataChanged();
    emit liveChannelsDataChanged();
    emit liveEpgDataChanged();
    emit playbackChanged();
}

void AppController::logout() {
    ++m_playLaunchSeq;
    if (m_personal) m_personal->stopSidecar();
    if (m_config) m_config->clearSession();
    m_profilePicked = false;
    m_allowAutoSelectProfile = true;
    m_profiles.clear();
    m_activeProfile.clear();
    m_canChangePassword = false;
    m_pendingPinProfileId = 0;
    m_pendingPinProfileName.clear();
    clearProfileScopedData();
    emit sessionChanged();
    emit profilesDataChanged();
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

void AppController::setMultiServerMode(const QString& mode) {
    if (m_config) {
        m_config->setMultiServerMode(mode);
    }
    if (m_proxy) {
        m_proxy->setClusterMode(multiServerMode());
    }
    emit settingsChanged();
}

void AppController::switchProfileRequest() {
    m_allowAutoSelectProfile = false;
    m_profilePicked = false;
    emit sessionChanged();
    loadProfiles();
}

void AppController::cancelProfileSwitch() {
    if (!authenticated()) return;
    m_pendingPinProfileId = 0;
    m_pendingPinProfileName.clear();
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
    const int prevPid = m_config ? m_config->activeProfileId() : 0;
    m_pendingPinProfileId = 0;
    m_pendingPinProfileName.clear();
    if (m_config) m_config->setActiveProfileId(profileId);
    if (prevPid > 0 && prevPid != profileId) {
        clearProfileScopedData();
    }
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
        titleObj.value(QStringLiteral("resume_position_ms")).toDouble() / 1000.0,
        QVariantList(),
        QVariantMap(),
        false,
        1.0,
        titleObj.value(QStringLiteral("best_channel_id")).toLongLong());
    return true;
}

void AppController::toggleWatchlist(qint64 titleId, bool currentlyInList) {
    m_api->setWatchlist(titleId, !currentlyInList);
}

void AppController::removeContinueWatching(qint64 titleId) {
    m_api->deleteProgress(titleId);
}

void AppController::buildEpisodeContextFromDetail(const QVariantMap& detail, int currentMsgId,
                                                  QVariantList* episodesOut, QVariantMap* nextEpOut,
                                                  QVariantMap* currentEpOut) {
    if (episodesOut) episodesOut->clear();
    if (nextEpOut) nextEpOut->clear();
    if (currentEpOut) currentEpOut->clear();
    const QVariantList seasons = detail.value(QStringLiteral("seasons")).toList();
    QVariantList flat;
    int matchedIdx = -1;
    for (int sIdx = 0; sIdx < seasons.size(); ++sIdx) {
        const QVariantMap seasonObj = seasons.at(sIdx).toMap();
        const int sNum = seasonObj.value(QStringLiteral("season"), sIdx + 1).toInt();
        const QVariantList eps = seasonObj.value(QStringLiteral("episodes")).toList();
        for (const QVariant& ev : eps) {
            QVariantMap ep = ev.toMap();
            if (!ep.contains(QStringLiteral("season")) || ep.value(QStringLiteral("season")).toInt() <= 0) {
                ep.insert(QStringLiteral("season"), sNum);
            }
            const QVariantMap bf = ep.value(QStringLiteral("best_file")).toMap();
            const QVariantList eds = ep.value(QStringLiteral("editions")).toList();
            if (bf.isEmpty() && !eds.isEmpty()) {
                ep.insert(QStringLiteral("best_file"), eds.first().toMap());
            }
            const QVariantMap effFile = ep.value(QStringLiteral("best_file")).toMap();
            const int epIdx = flat.size();
            flat.append(ep);
            if (currentMsgId > 0) {
                if (effFile.value(QStringLiteral("msg_id")).toInt() == currentMsgId) {
                    matchedIdx = epIdx;
                } else {
                    for (const QVariant& edv : eds) {
                        if (edv.toMap().value(QStringLiteral("msg_id")).toInt() == currentMsgId) {
                            matchedIdx = epIdx;
                            break;
                        }
                    }
                }
            }
        }
    }
    if (episodesOut) *episodesOut = flat;
    if (currentEpOut && matchedIdx >= 0 && matchedIdx < flat.size()) {
        *currentEpOut = flat.at(matchedIdx).toMap();
    }
    if (nextEpOut && matchedIdx >= 0 && matchedIdx + 1 < flat.size()) {
        *nextEpOut = flat.at(matchedIdx + 1).toMap();
    }
}

void AppController::buildEpisodeContext(qint64 titleId, int currentMsgId, QVariantList* episodesOut, QVariantMap* nextEpOut) const {
    if (episodesOut) episodesOut->clear();
    if (nextEpOut) nextEpOut->clear();
    if (titleId <= 0 || m_currentDetail.value(QStringLiteral("title")).toMap().value(QStringLiteral("id")).toLongLong() != titleId) {
        return;
    }
    buildEpisodeContextFromDetail(m_currentDetail, currentMsgId, episodesOut, nextEpOut);
}

void AppController::playMedia(qint64 titleId, int msgId, const QString& title, const QString& subtitleText,
                              const QString& streamUrl, const QString& downloadUrl, const QString& fileName,
                              const QString& qualityLabel, const QString& posterUrl, double resumeSec,
                              const QVariantList& subtitleTracks, const QVariantMap& nextEpisode,
                              bool initialPaused, double initialSpeed, qint64 sourceChannelId) {
    if (m_music) m_music->pauseForExternalVideo();
    if (m_proxy) m_proxy->clearManualMirrorOverride();
    m_prebufferedNextEpKey.clear();
    const quint64 launchSeq = ++m_playLaunchSeq;

    if (m_downloads && titleId > 0) {
        const QString offlinePath = m_downloads->completedPathForTitle(titleId, msgId);
        if (!offlinePath.isEmpty() && m_proxy) {
            finalizePlayMedia(titleId, msgId, title, subtitleText, streamUrl, downloadUrl, fileName,
                              qualityLabel, posterUrl, resumeSec, subtitleTracks, nextEpisode,
                              initialPaused, initialSpeed, true, m_proxy->registerOfflineFile(offlinePath));
            return;
        }
    }

    if (m_proxy && m_personal && m_personal->canRoutePersonal() && msgId > 0) {
        const QString mode = m_personal->routingMode();
        const QString cached = m_personal->cachedPersonalStreamUrl(sourceChannelId, msgId);
        if (!cached.isEmpty()) {
            finalizePlayMedia(titleId, msgId, title, subtitleText, streamUrl, downloadUrl, fileName,
                              qualityLabel, posterUrl, resumeSec, subtitleTracks, nextEpisode,
                              initialPaused, initialSpeed, false,
                              m_proxy->registerStreamWithPersonal(streamUrl, cached, mode, {}, fileName));
            return;
        }
        const int deadlineMs = (mode == QStringLiteral("strict")) ? 15000 : 3500;
        m_personal->ensureMediaForPlayback(
            titleId, sourceChannelId, msgId, title, posterUrl, false, deadlineMs,
            [this, launchSeq, mode, titleId, msgId, title, subtitleText, streamUrl, downloadUrl, fileName,
             qualityLabel, posterUrl, resumeSec, subtitleTracks, nextEpisode, initialPaused, initialSpeed](const QString& personalUrl) {
                if (launchSeq != m_playLaunchSeq) return;
                if (mode == QStringLiteral("strict") && personalUrl.isEmpty()) {
                    showToast(QStringLiteral("Personal channel could not prepare this video — switch routing mode to Auto or Server Only in Settings."));
                    return;
                }
                const QString eff = m_proxy
                                        ? m_proxy->registerStreamWithPersonal(streamUrl, personalUrl, mode, {}, fileName)
                                        : streamUrl;
                finalizePlayMedia(titleId, msgId, title, subtitleText, streamUrl, downloadUrl, fileName,
                                  qualityLabel, posterUrl, resumeSec, subtitleTracks, nextEpisode,
                                  initialPaused, initialSpeed, false, eff);
            });
        return;
    }

    const QString effectiveUrl = m_proxy ? m_proxy->registerStream(streamUrl, {}, fileName) : streamUrl;
    finalizePlayMedia(titleId, msgId, title, subtitleText, streamUrl, downloadUrl, fileName,
                      qualityLabel, posterUrl, resumeSec, subtitleTracks, nextEpisode,
                      initialPaused, initialSpeed, false, effectiveUrl);
}

void AppController::finalizePlayMedia(qint64 titleId, int msgId, const QString& title, const QString& subtitleText,
                                      const QString& streamUrl, const QString& downloadUrl, const QString& fileName,
                                      const QString& qualityLabel, const QString& posterUrl, double resumeSec,
                                      const QVariantList& subtitleTracks, const QVariantMap& nextEpisode,
                                      bool initialPaused, double initialSpeed, bool isOffline, const QString& effectiveUrl) {
    QVariantList resolvedEpisodes;
    QVariantMap autoNextEpisode;
    buildEpisodeContext(titleId, msgId, &resolvedEpisodes, &autoNextEpisode);
    const QVariantMap effectiveNextEp = nextEpisode.isEmpty() ? autoNextEpisode : nextEpisode;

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
    pb.insert(QStringLiteral("next_episode"), effectiveNextEp);
    pb.insert(QStringLiteral("episodes"), resolvedEpisodes);
    pb.insert(QStringLiteral("is_live"), false);
    pb.insert(QStringLiteral("is_offline"), isOffline);
    pb.insert(QStringLiteral("initial_paused"), initialPaused);
    pb.insert(QStringLiteral("initial_speed"), initialSpeed > 0.1 ? initialSpeed : 1.0);

    m_currentPlayback = pb;
    emit playbackChanged();

    // Hydrate series episodes & next_episode in background when launched from Continue Watching / Quick Play
    if (titleId > 0 && resolvedEpisodes.isEmpty() && m_api) {
        m_pendingEpisodeHydrationTitleId = titleId;
        m_api->fetchTitleDetail(titleId);
    } else {
        m_pendingEpisodeHydrationTitleId = 0;
    }

    if (playerEngine() == QStringLiteral("vlc") && m_vlc && m_vlc->available()) {
        m_vlc->openUrl(effectiveUrl, title);
        showToast(QStringLiteral("Opened \"%1\" in VLC Player").arg(title));
        return;
    }
    emit theaterRequested(pb);
}

void AppController::playEpisodeItem(const QVariantMap& episodeObj) {
    const QVariantMap bf = episodeObj.value(QStringLiteral("best_file")).toMap();
    if (bf.isEmpty()) return;
    const QString streamUrl = bf.value(QStringLiteral("stream_url")).toString().trimmed();
    if (streamUrl.isEmpty()) {
        showToast(QStringLiteral("No stream URL available for this episode"));
        return;
    }
    const qint64 tid = m_currentPlayback.value(QStringLiteral("title_id")).toLongLong();
    const QString showTitle = m_currentPlayback.value(QStringLiteral("title")).toString();
    const QString poster = m_currentPlayback.value(QStringLiteral("poster_url")).toString();
    const int seasonNum = episodeObj.value(QStringLiteral("season")).toInt();
    const int epNum = episodeObj.value(QStringLiteral("episode")).toInt();
    const QString ql = bf.value(QStringLiteral("quality_label")).toString();
    const QString sub = QStringLiteral("S%1E%2").arg(seasonNum, 2, 10, QChar('0')).arg(epNum, 2, 10, QChar('0')) +
                        (ql.isEmpty() ? QString() : QStringLiteral(" \u2022 ") + ql);
    playMedia(
        tid,
        bf.value(QStringLiteral("msg_id")).toInt(),
        showTitle,
        sub,
        streamUrl,
        bf.value(QStringLiteral("download_url")).toString(),
        bf.value(QStringLiteral("file_name")).toString(),
        ql,
        poster,
        0.0,
        m_currentPlayback.value(QStringLiteral("subtitles")).toList(),
        QVariantMap(),
        false,
        1.0,
        bf.value(QStringLiteral("channel_id")).toLongLong());
}

void AppController::prebufferNextEpisode() {
    if (!m_proxy || m_currentPlayback.isEmpty() || m_currentPlayback.value(QStringLiteral("is_live")).toBool()) return;
    const QVariantMap nxt = m_currentPlayback.value(QStringLiteral("next_episode")).toMap();
    const QVariantMap bf = nxt.value(QStringLiteral("best_file")).toMap();
    const QString rawUrl = bf.value(QStringLiteral("stream_url")).toString().trimmed();
    const int msgId = bf.value(QStringLiteral("msg_id")).toInt();
    if (rawUrl.isEmpty()) return;
    const qint64 tid = m_currentPlayback.value(QStringLiteral("title_id")).toLongLong();
    const QString key = QString::number(tid) + QLatin1Char(':') + QString::number(msgId);
    if (m_prebufferedNextEpKey == key) return;
    m_prebufferedNextEpKey = key;
    if (m_personal && m_personal->canRoutePersonal() && msgId > 0) {
        m_personal->ensureMediaForPlayback(
            tid,
            bf.value(QStringLiteral("channel_id")).toLongLong(),
            msgId,
            m_currentPlayback.value(QStringLiteral("title")).toString(),
            m_currentPlayback.value(QStringLiteral("poster_url")).toString(),
            true,
            0,
            nullptr);
        if (m_personal->routingMode() == QStringLiteral("strict")) {
            return;
        }
    }
    m_proxy->prefetchStream(rawUrl, 2097152);
}

void AppController::playOfflineFile(const QString& downloadId) {
    if (!m_downloads) return;
    if (m_music) m_music->pauseForExternalVideo();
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
            pb.insert(QStringLiteral("initial_paused"), false);
            pb.insert(QStringLiteral("initial_speed"), 1.0);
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
    QString effectiveUrl = url.trimmed();
    if (effectiveUrl.isEmpty()) {
        showToast(QStringLiteral("No stream URL available for VLC"));
        return;
    }
    const QUrl parsed(effectiveUrl);
    const QString scheme = parsed.scheme().toLower();
    const QString path = parsed.path();
    const bool isProxyLocal = m_proxy && effectiveUrl.startsWith(m_proxy->baseUrl(), Qt::CaseInsensitive);
    if (m_proxy && !isProxyLocal &&
        (scheme == QStringLiteral("http") || scheme == QStringLiteral("https")) &&
        (path.contains(QStringLiteral("/stream/")) || path.contains(QStringLiteral("/dl/")))) {
        m_proxy->clearManualMirrorOverride();
        effectiveUrl = m_proxy->registerStream(effectiveUrl, {}, QFileInfo(path).fileName());
    }
    if (m_vlc->openUrl(effectiveUrl, title)) {
        showToast(QStringLiteral("Launched in VLC Player"));
    } else {
        showToast(QStringLiteral("Failed launching VLC Player"));
    }
}

void AppController::playStreamInVlc(qint64 titleId, int msgId, const QString& streamUrl, const QString& title, const QString& fileName) {
    if (!m_vlc || !m_vlc->available()) {
        showToast(QStringLiteral("VLC Media Player not detected on this PC"));
        return;
    }
    QString targetUrl;
    if (m_downloads && titleId > 0) {
        const QString offlinePath = m_downloads->completedPathForTitle(titleId, msgId);
        if (!offlinePath.isEmpty()) {
            targetUrl = m_proxy ? m_proxy->registerOfflineFile(offlinePath)
                                : QUrl::fromLocalFile(offlinePath).toString();
        }
    }
    const QString trimmed = streamUrl.trimmed();
    if (targetUrl.isEmpty() && !trimmed.isEmpty()) {
        if (m_proxy) {
            m_proxy->clearManualMirrorOverride();
            targetUrl = m_proxy->registerStream(trimmed, {}, fileName);
        } else {
            targetUrl = trimmed;
        }
    }
    if (targetUrl.isEmpty()) {
        showToast(QStringLiteral("No stream URL available for VLC"));
        return;
    }
    if (m_vlc->openUrl(targetUrl, title)) {
        showToast(QStringLiteral("Opened \"%1\" in VLC Player").arg(title.isEmpty() ? QStringLiteral("stream") : title));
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

void AppController::loadLiveEpg(const QString& channelId) {
    if (!authenticated() || !profileSelected() || channelId.trimmed().isEmpty()) return;
    m_liveEpgData.clear();
    emit liveEpgDataChanged();
    m_api->fetchLiveEpg(channelId.trimmed());
}

void AppController::toggleLiveFavorite(const QString& channelId, bool currentlyFav) {
    m_api->setLiveFavorite(channelId, !currentlyFav);
}

void AppController::playLiveChannel(const QVariantMap& channel, int streamIndex) {
    if (m_music) m_music->pauseForExternalVideo();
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
    pb.insert(QStringLiteral("initial_paused"), false);
    pb.insert(QStringLiteral("initial_speed"), 1.0);

    m_currentPlayback = pb;
    emit playbackChanged();
    const QString chId = channel.value(QStringLiteral("channel_id")).toString();
    if (!chId.isEmpty()) loadLiveEpg(chId);

    if (playerEngine() == QStringLiteral("vlc") && m_vlc && m_vlc->available()) {
        m_vlc->openUrl(url, chName);
        showToast(QStringLiteral("Opened %1 in VLC Player").arg(chName));
        return;
    }
    emit theaterRequested(pb);
}

void AppController::sendVideoHandoff(qint64 positionMs) {
    if (!m_sync || m_currentPlayback.isEmpty()) return;
    const bool isLive = m_currentPlayback.value(QStringLiteral("is_live")).toBool();
    QVariantMap payload;
    payload.insert(QStringLiteral("kind"), isLive ? QStringLiteral("live") : QStringLiteral("video"));
    payload.insert(QStringLiteral("title"), m_currentPlayback.value(QStringLiteral("title")).toString());
    payload.insert(QStringLiteral("subtitle"), m_currentPlayback.value(QStringLiteral("subtitle")).toString());
    payload.insert(QStringLiteral("title_id"), m_currentPlayback.value(QStringLiteral("title_id")).toLongLong());
    payload.insert(QStringLiteral("msg_id"), m_currentPlayback.value(QStringLiteral("msg_id")).toInt());
    payload.insert(QStringLiteral("stream_url"),
                   isLive ? m_currentPlayback.value(QStringLiteral("playback_url")).toString()
                          : m_currentPlayback.value(QStringLiteral("raw_stream_url")).toString());
    payload.insert(QStringLiteral("cover_url"), m_currentPlayback.value(QStringLiteral("poster_url")).toString());
    payload.insert(QStringLiteral("position_ms"), qMax<qint64>(0, positionMs));
    if (isLive) {
        payload.insert(QStringLiteral("live_channel_id"),
                       m_currentPlayback.value(QStringLiteral("live_channel")).toMap().value(QStringLiteral("channel_id")).toString());
    }
    m_sync->sendHandoff(payload);
}

void AppController::sendMusicHandoff() {
    if (!m_sync || !m_music || !m_music->hasTrack()) return;
    const QVariantMap tr = m_music->currentTrack();
    QVariantMap payload;
    payload.insert(QStringLiteral("kind"), QStringLiteral("music"));
    payload.insert(QStringLiteral("song_id"), tr.value(QStringLiteral("id")).toString());
    payload.insert(QStringLiteral("title"), tr.value(QStringLiteral("name")).toString());
    payload.insert(QStringLiteral("subtitle"), tr.value(QStringLiteral("artist")).toString());
    payload.insert(QStringLiteral("cover_url"), tr.value(QStringLiteral("cover")).toString());
    payload.insert(QStringLiteral("position_ms"), qMax<qint64>(0, static_cast<qint64>(m_music->position() * 1000.0)));
    m_sync->sendHandoff(payload);
}

void AppController::acceptPendingHandoff() {
    if (!m_sync || !m_sync->hasPendingHandoff()) return;
    const QVariantMap h = m_sync->pendingHandoff();
    const QString kind = h.value(QStringLiteral("kind")).toString();
    const QString srcDev = h.value(QStringLiteral("source_device")).toString();
    const qint64 posMs = h.value(QStringLiteral("position_ms")).toLongLong();
    m_sync->consumeHandoff();

    if (kind == QStringLiteral("music")) {
        const QString songId = h.value(QStringLiteral("song_id")).toString();
        if (!songId.isEmpty() && m_music) {
            m_music->playSongById(songId, posMs / 1000.0,
                                  srcDev.isEmpty() ? QStringLiteral("Handoff") : QStringLiteral("Handoff \u2022 ") + srcDev);
            m_music->setExpandedStage(true);
        }
        return;
    }

    if (kind == QStringLiteral("live")) {
        const QString chId = h.value(QStringLiteral("live_channel_id")).toString();
        const QString streamUrl = h.value(QStringLiteral("stream_url")).toString();
        const QString chName = h.value(QStringLiteral("title")).toString();
        QVariantMap ch;
        ch.insert(QStringLiteral("channel_id"), chId);
        ch.insert(QStringLiteral("name"), chName.isEmpty() ? QStringLiteral("Live Channel") : chName);
        ch.insert(QStringLiteral("logo_url"), h.value(QStringLiteral("cover_url")).toString());
        QVariantMap sObj;
        sObj.insert(QStringLiteral("url"), streamUrl);
        sObj.insert(QStringLiteral("quality"), QStringLiteral("Handoff"));
        ch.insert(QStringLiteral("streams"), QVariantList{sObj});
        playLiveChannel(ch, 0);
        return;
    }

    const qint64 tid = h.value(QStringLiteral("title_id")).toLongLong();
    const int mid = h.value(QStringLiteral("msg_id")).toInt();
    const QString streamUrl = h.value(QStringLiteral("stream_url")).toString();
    if (!streamUrl.isEmpty()) {
        const QString title = h.value(QStringLiteral("title")).toString();
        playMedia(tid, mid, title.isEmpty() ? QStringLiteral("AuroraPlay") : title,
                  h.value(QStringLiteral("subtitle")).toString(),
                  streamUrl, streamUrl,
                  (title.isEmpty() ? QStringLiteral("video") : title) + QStringLiteral(".mkv"),
                  QString(), h.value(QStringLiteral("cover_url")).toString(), posMs / 1000.0);
    } else if (tid > 0) {
        openTitleDetail(tid);
        emit detailNavigationRequested(tid);
        showToast(QStringLiteral("Opened title handed off from %1").arg(srcDev));
    }
}

void AppController::launchPartyMedia(const QVariantMap& room) {
    if (room.isEmpty()) return;
    const QString mediaType = room.value(QStringLiteral("media_type")).toString().trimmed().toLower();
    const QString liveChId = room.value(QStringLiteral("live_channel_id")).toString().trimmed();
    const qint64 titleId = room.value(QStringLiteral("title_id")).toLongLong();

    if (mediaType == QStringLiteral("live") && !liveChId.isEmpty()) {
        m_pendingPartyLaunch.clear();
        m_pendingPartyLaunchAtMs = 0;
        QVariantMap matched;
        for (const QVariant& cv : m_liveChannels) {
            const QVariantMap ch = cv.toMap();
            if (ch.value(QStringLiteral("channel_id")).toString() == liveChId) {
                matched = ch;
                break;
            }
        }
        if (matched.isEmpty()) {
            matched.insert(QStringLiteral("channel_id"), liveChId);
            const QString title = room.value(QStringLiteral("title")).toString().trimmed();
            const QString subtitle = room.value(QStringLiteral("subtitle")).toString().trimmed();
            matched.insert(QStringLiteral("name"), title.isEmpty() ? QStringLiteral("Live Channel") : title);
            matched.insert(QStringLiteral("logo_url"), room.value(QStringLiteral("poster_url")).toString().trimmed());
            const QString streamUrl = room.value(QStringLiteral("stream_url")).toString().trimmed();
            if (!streamUrl.isEmpty()) {
                QVariantMap sObj;
                sObj.insert(QStringLiteral("url"), streamUrl);
                sObj.insert(QStringLiteral("quality"), subtitle.isEmpty() ? QStringLiteral("Watch Party") : subtitle);
                matched.insert(QStringLiteral("streams"), QVariantList{sObj});
            }
        }
        playLiveChannel(matched, 0);
        return;
    }

    if (titleId > 0 && m_api) {
        m_pendingPartyLaunch = room;
        m_pendingPartyLaunchAtMs = QDateTime::currentMSecsSinceEpoch();
        m_detailLoading = true;
        emit busyChanged();
        m_api->fetchTitleDetail(titleId);
        return;
    }

    m_pendingPartyLaunch.clear();
    m_pendingPartyLaunchAtMs = 0;
    launchPartyMediaDirect(room);
}

void AppController::launchPendingPartyFromDetail(qint64 titleId, const QVariantMap& detail, const QVariantMap& room) {
    const int targetMsgId = room.value(QStringLiteral("msg_id")).toInt();
    const QVariantList files = detail.value(QStringLiteral("files")).toList();
    QVariantMap matchedFile;
    if (targetMsgId > 0) {
        for (const QVariant& fv : files) {
            const QVariantMap fm = fv.toMap();
            if (fm.value(QStringLiteral("msg_id")).toInt() == targetMsgId) {
                matchedFile = fm;
                break;
            }
        }
        if (matchedFile.isEmpty()) {
            for (const QVariant& sv : detail.value(QStringLiteral("seasons")).toList()) {
                for (const QVariant& ev : sv.toMap().value(QStringLiteral("episodes")).toList()) {
                    const QVariantMap ep = ev.toMap();
                    const QVariantMap bf = ep.value(QStringLiteral("best_file")).toMap();
                    if (bf.value(QStringLiteral("msg_id")).toInt() == targetMsgId) {
                        matchedFile = bf;
                        break;
                    }
                    for (const QVariant& edv : ep.value(QStringLiteral("editions")).toList()) {
                        const QVariantMap ed = edv.toMap();
                        if (ed.value(QStringLiteral("msg_id")).toInt() == targetMsgId) {
                            matchedFile = ed;
                            break;
                        }
                    }
                    if (!matchedFile.isEmpty()) break;
                }
                if (!matchedFile.isEmpty()) break;
            }
        }
    }
    if (matchedFile.isEmpty() && !files.isEmpty()) {
        matchedFile = files.first().toMap();
    }

    const QVariantMap titleObj = detail.value(QStringLiteral("title")).toMap();
    QString resolvedTitle = titleObj.value(QStringLiteral("title")).toString().trimmed();
    if (resolvedTitle.isEmpty()) resolvedTitle = room.value(QStringLiteral("title")).toString().trimmed();
    if (resolvedTitle.isEmpty()) resolvedTitle = QStringLiteral("Watch Party");

    QString posterUrl = titleObj.value(QStringLiteral("card_image")).toString().trimmed();
    if (posterUrl.isEmpty()) posterUrl = titleObj.value(QStringLiteral("poster_url")).toString().trimmed();
    if (posterUrl.isEmpty()) posterUrl = room.value(QStringLiteral("poster_url")).toString().trimmed();

    QString streamUrl = matchedFile.value(QStringLiteral("stream_url")).toString().trimmed();
    if (streamUrl.isEmpty()) streamUrl = room.value(QStringLiteral("stream_url")).toString().trimmed();
    if (streamUrl.isEmpty()) {
        showToast(QStringLiteral("No playable stream URL found for this Watch Party"));
        return;
    }

    const QString downloadUrl = matchedFile.value(QStringLiteral("download_url")).toString().trimmed();
    const QString qualityLabel = matchedFile.value(QStringLiteral("quality_label")).toString().trimmed();
    QString fileName = matchedFile.value(QStringLiteral("file_name")).toString().trimmed();
    if (fileName.isEmpty()) fileName = resolvedTitle + QStringLiteral(".mkv");
    const int resolvedMsgId = matchedFile.value(QStringLiteral("msg_id")).toInt() > 0
                                  ? matchedFile.value(QStringLiteral("msg_id")).toInt()
                                  : targetMsgId;

    QString resolvedSubtitle = room.value(QStringLiteral("subtitle")).toString().trimmed();
    const int sNum = matchedFile.value(QStringLiteral("season")).toInt();
    const int eNum = matchedFile.value(QStringLiteral("episode")).toInt();
    if (sNum > 0 && eNum > 0) {
        resolvedSubtitle = QStringLiteral("S%1E%2").arg(sNum, 2, 10, QChar('0')).arg(eNum, 2, 10, QChar('0')) +
                           (qualityLabel.isEmpty() ? QString() : QStringLiteral(" \u2022 ") + qualityLabel);
    } else if (resolvedSubtitle.isEmpty()) {
        resolvedSubtitle = qualityLabel;
    }

    qint64 posMs = qMax<qint64>(0, room.value(QStringLiteral("position_ms")).toLongLong());
    const bool playing = room.value(QStringLiteral("playing")).toBool();
    const double rawSpeed = room.value(QStringLiteral("speed"), 1.0).toDouble();
    const double effSpeed = (rawSpeed >= 0.25 && rawSpeed <= 4.0) ? rawSpeed : 1.0;
    if (playing && m_pendingPartyLaunchAtMs > 0) {
        const qint64 elapsed = qMax<qint64>(0, QDateTime::currentMSecsSinceEpoch() - m_pendingPartyLaunchAtMs);
        posMs += static_cast<qint64>(elapsed * effSpeed);
    }
    m_pendingPartyLaunchAtMs = 0;

    playMedia(
        titleId,
        resolvedMsgId,
        resolvedTitle,
        resolvedSubtitle,
        streamUrl,
        downloadUrl,
        fileName,
        qualityLabel,
        posterUrl,
        static_cast<double>(posMs) / 1000.0,
        detail.value(QStringLiteral("subtitles")).toList(),
        QVariantMap(),
        !playing,
        effSpeed,
        matchedFile.value(QStringLiteral("channel_id")).toLongLong());
}

void AppController::launchPartyMediaDirect(const QVariantMap& room) {
    const QString mediaType = room.value(QStringLiteral("media_type")).toString().trimmed().toLower();
    const QString liveChId = room.value(QStringLiteral("live_channel_id")).toString().trimmed();
    const QString streamUrl = room.value(QStringLiteral("stream_url")).toString().trimmed();
    const QString title = room.value(QStringLiteral("title")).toString().trimmed();
    const QString subtitle = room.value(QStringLiteral("subtitle")).toString().trimmed();
    const QString posterUrl = room.value(QStringLiteral("poster_url")).toString().trimmed();

    if (mediaType == QStringLiteral("live")) {
        QVariantMap ch;
        ch.insert(QStringLiteral("channel_id"), liveChId);
        ch.insert(QStringLiteral("name"), title.isEmpty() ? QStringLiteral("Live Channel") : title);
        ch.insert(QStringLiteral("logo_url"), posterUrl);
        if (!streamUrl.isEmpty()) {
            QVariantMap sObj;
            sObj.insert(QStringLiteral("url"), streamUrl);
            sObj.insert(QStringLiteral("quality"), subtitle.isEmpty() ? QStringLiteral("Watch Party") : subtitle);
            ch.insert(QStringLiteral("streams"), QVariantList{sObj});
        }
        playLiveChannel(ch, 0);
        return;
    }

    if (streamUrl.isEmpty()) {
        showToast(QStringLiteral("No playable stream URL in Watch Party room"));
        return;
    }

    const qint64 titleId = room.value(QStringLiteral("title_id")).toLongLong();
    const int msgId = room.value(QStringLiteral("msg_id")).toInt();
    const qint64 posMs = qMax<qint64>(0, room.value(QStringLiteral("position_ms")).toLongLong());
    const bool playing = room.value(QStringLiteral("playing")).toBool();
    const double rawSpeed = room.value(QStringLiteral("speed"), 1.0).toDouble();
    const double effSpeed = (rawSpeed >= 0.25 && rawSpeed <= 4.0) ? rawSpeed : 1.0;

    const QString pathName = QFileInfo(QUrl(streamUrl).path()).fileName();
    const QString fileName = pathName.isEmpty()
                                 ? ((title.isEmpty() ? QStringLiteral("video") : title) + QStringLiteral(".mkv"))
                                 : pathName;

    playMedia(
        titleId,
        msgId,
        title.isEmpty() ? QStringLiteral("Watch Party") : title,
        subtitle,
        streamUrl,
        streamUrl,
        fileName,
        QString(),
        posterUrl,
        static_cast<double>(posMs) / 1000.0,
        QVariantList(),
        QVariantMap(),
        !playing,
        effSpeed);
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

void AppController::openExternalUrl(const QString& url) const {
    const QUrl u(url.trimmed());
    if (u.isValid()) QDesktopServices::openUrl(u);
}

QString AppController::urlToLocalPath(const QUrl& url) const {
    return url.toLocalFile();
}
