#include "core/MusicController.hpp"

#include "core/AppConfigStore.hpp"
#include "core/AuroraApiClient.hpp"
#include "core/BulkMusicStudioController.hpp"
#include "core/DownloadManager.hpp"
#include "core/MusicMp3Exporter.hpp"
#include "player/AudioSpectrumAnalyzer.hpp"
#include "player/MpvAudioPlayer.hpp"

#include <QDateTime>
#include <QDir>
#include <QFile>
#include <QFileInfo>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QNetworkReply>
#include <QRandomGenerator>
#include <QRegularExpression>
#include <QSaveFile>
#include <QUrlQuery>
#include <QUuid>
#include <algorithm>

namespace {
QString normalizeImageUrlString(const QString& raw) {
    QString s = raw.trimmed();
    if (s.startsWith(QStringLiteral("http://"), Qt::CaseInsensitive) &&
        (s.contains(QStringLiteral("saavncdn.com")) || s.contains(QStringLiteral("jiosaavn.com")))) {
        s.replace(0, 7, QStringLiteral("https://"));
    }
    return s;
}
} // namespace

MusicController::MusicController(AppConfigStore* config, AuroraApiClient* api, QObject* parent)
    : QObject(parent),
      m_config(config),
      m_api(api),
      m_player(new MpvAudioPlayer(this)),
      m_analyzer(new AudioSpectrumAnalyzer(this)),
      m_mp3Exporter(new MusicMp3Exporter(config, api, this)),
      m_studio(new BulkMusicStudioController(config, api, m_mp3Exporter, this)),
      m_sessionId(QUuid::createUuid().toString(QUuid::WithoutBraces)) {
    m_spectrumBands10 = QVariantList(AudioSpectrumAnalyzer::kBandCount10, AudioSpectrumAnalyzer::kFloorLevel);
    m_spectrumBars36 = QVariantList(AudioSpectrumAnalyzer::kBarCount36, AudioSpectrumAnalyzer::kFloorLevel);

    loadPrefs();
    loadOfflineIndex();

    m_mp3Exporter->setCandidateResolver([this](const QVariantMap& song) {
        return buildCandidateUrls(normalizeSong(song, m_api));
    });
    connect(m_mp3Exporter, &MusicMp3Exporter::toastRequested, this, &MusicController::toastRequested);

    m_studio->setSongNormalizer([this](const QVariantMap& raw) {
        return normalizeSong(raw, m_api);
    });
    m_studio->setPlayAllCallback([this](const QVariantList& songs, const QString& label) {
        if (songs.isEmpty()) return;
        m_playContextLabel = label;
        playSong(songs.first().toMap(), songs, 0, 0.0);
    });
    m_studio->setLibraryRefreshCallback([this]() {
        loadLibrary();
    });
    connect(m_studio, &BulkMusicStudioController::toastRequested, this, &MusicController::toastRequested);

    connect(m_analyzer, &AudioSpectrumAnalyzer::spectrumUpdated, this,
            [this](const QVariantList& bands10, const QVariantList& bars36) {
        m_spectrumBands10 = bands10;
        m_spectrumBars36 = bars36;
        emit spectrumChanged();
    });
    connect(this, &MusicController::playbackStateChanged, this, &MusicController::updateSpectrumCaptureState);
    connect(this, &MusicController::uiStateChanged, this, &MusicController::updateSpectrumCaptureState);

    m_player->setVolume(m_volume);
    m_player->setSpeed(m_speed);
    m_player->setEqualizer(m_eqEnabled, m_eqBands, deepBassActive());

    connect(m_player, &MpvAudioPlayer::pausedChanged, this, [this]() {
        emit playbackStateChanged();
        if (m_audioLoadedForCurrent && hasTrack()) {
            scheduleResumeSave(m_player->paused());
        }
    });
    connect(m_player, &MpvAudioPlayer::bufferingChanged, this, &MusicController::playbackStateChanged);
    connect(m_player, &MpvAudioPlayer::positionChanged, this, [this]() {
        if (m_audioLoadedForCurrent) {
            emit progressChanged();
            scheduleResumeSave(false);
            if (hasTrack() && !currentSongId().isEmpty() && m_engagedSongId != currentSongId()) {
                const double pos = position();
                const double dur = duration();
                const double threshold = (dur > 10.0) ? qMin(30.0, dur * 0.5) : 30.0;
                if (pos >= threshold) {
                    m_engagedSongId = currentSongId();
                    m_consecutiveEarlySkips = 0;
                    recordServerEvent(QStringLiteral("play_engaged"), m_currentTrack, static_cast<int>(pos));
                }
            }
            // P6: pre-buffer next queued track 15s before EOF so transition has zero TCP/cache stall
            if (hasTrack() && m_api && !m_shuffle && m_repeatMode != QStringLiteral("one") && m_queue.size() > 1) {
                const double pos = position();
                const double dur = duration();
                const double rem = dur - pos;
                if (dur > 18.0 && rem <= 15.0 && rem > 1.5) {
                    int nextIdx = m_queueIndex + 1;
                    if (nextIdx >= m_queue.size()) {
                        nextIdx = (m_repeatMode == QStringLiteral("all")) ? 0 : -1;
                    }
                    if (nextIdx >= 0 && nextIdx < m_queue.size()) {
                        const QVariantMap nxtSong = m_queue.at(nextIdx).toMap();
                        const QString nxtId = nxtSong.value(QStringLiteral("id")).toString();
                        const QString pairKey = currentSongId() + QStringLiteral("->") + nxtId;
                        if (!nxtId.isEmpty() && nxtId != currentSongId() && m_prebufferedNextKey != pairKey) {
                            m_prebufferedNextKey = pairKey;
                            const QStringList nextCands = buildCandidateUrls(nxtSong);
                            if (!nextCands.isEmpty()) {
                                m_api->prefetchRange(nextCands.first(), 524288);
                            }
                        }
                    }
                }
            }
        }
    });
    connect(m_player, &MpvAudioPlayer::durationChanged, this, &MusicController::progressChanged);
    connect(m_player, &MpvAudioPlayer::trackEnded, this, &MusicController::handlePlayerEnded);

    m_resumeDebounce.setSingleShot(true);
    m_resumeDebounce.setInterval(2000);
    connect(&m_resumeDebounce, &QTimer::timeout, this, [this]() {
        flushResumeSave(m_pendingServerSync);
        m_pendingServerSync = false;
    });

    m_serverSyncTimer.setInterval(12000);
    connect(&m_serverSyncTimer, &QTimer::timeout, this, [this]() {
        if (playing() && hasTrack()) {
            flushResumeSave(true);
            recordServerEvent(QStringLiteral("play_progress"), m_currentTrack, static_cast<int>(position()));
        }
    });
    m_serverSyncTimer.start();

    m_sleepCountdown.setInterval(1000);
    connect(&m_sleepCountdown, &QTimer::timeout, this, [this]() {
        if (m_sleepTimerMode == QStringLiteral("off") || m_sleepTimerMode == QStringLiteral("track")) {
            m_sleepCountdown.stop();
            return;
        }
        if (m_sleepRemainingSec <= 1) {
            m_sleepRemainingSec = 0;
            m_sleepTimerMode = QStringLiteral("off");
            m_sleepCountdown.stop();
            if (playing()) {
                m_player->setPaused(true);
            }
            emit settingsChanged();
            emit toastRequested(QStringLiteral("Sleep timer paused music playback"));
            return;
        }
        --m_sleepRemainingSec;
        emit settingsChanged();
    });
}

MusicController::~MusicController() {
    if (m_analyzer) {
        m_analyzer->setActive(false);
    }
    flushResumeSave(false);
    savePrefs();
}

void MusicController::updateSpectrumCaptureState() {
    if (!m_analyzer) return;
    m_analyzer->setActive(playing() && m_expandedStage);
}

QString MusicController::prefsPath() const {
    if (!m_config) return {};
    return QDir(m_config->configDir()).filePath(QStringLiteral("music_prefs.json"));
}

QString MusicController::resumeStatePath() const {
    if (!m_config) return {};
    const QString user = m_sessionUser.trimmed().isEmpty() ? QStringLiteral("anon") : m_sessionUser.trimmed();
    const QString safeUser = DownloadManager::sanitizeFileName(user);
    return QDir(m_config->configDir()).filePath(
        QStringLiteral("music_resume_%1_p%2.json").arg(safeUser).arg(m_sessionProfileId));
}

QString MusicController::offlineMusicDir() const {
    const QString base = m_config ? m_config->downloadDir() : QString();
    if (base.isEmpty()) return {};
    return QDir(base).filePath(QStringLiteral("Music"));
}

QString MusicController::offlineIndexPath() const {
    const QString dir = offlineMusicDir();
    return dir.isEmpty() ? QString() : QDir(dir).filePath(QStringLiteral("offline_index.json"));
}

bool MusicController::paused() const {
    if (!hasTrack()) return true;
    return m_audioLoadedForCurrent ? m_player->paused() : true;
}

bool MusicController::buffering() const {
    return m_audioLoadedForCurrent && m_player->buffering();
}

double MusicController::position() const {
    if (!hasTrack()) return 0.0;
    return m_audioLoadedForCurrent ? m_player->position() : m_restoredPosSec;
}

double MusicController::duration() const {
    if (!hasTrack()) return 0.0;
    const double mpvDur = m_audioLoadedForCurrent ? m_player->duration() : 0.0;
    if (mpvDur > 0.5) return mpvDur;
    return m_currentTrack.value(QStringLiteral("duration_sec")).toDouble();
}

double MusicController::progressRatio() const {
    const double d = duration();
    if (d <= 0.1) return 0.0;
    return qBound(0.0, position() / d, 1.0);
}

bool MusicController::isCurrentLiked() const {
    const QString id = currentSongId();
    if (id.isEmpty()) return false;
    return m_likedIds.contains(id) || m_currentTrack.value(QStringLiteral("is_liked")).toBool();
}

void MusicController::setExpandedStage(bool expanded) {
    if (m_expandedStage != expanded) {
        m_expandedStage = expanded;
        if (expanded && hasTrack() && m_lyricsSongId != currentSongId()) {
            fetchLyricsForCurrent();
        }
        emit uiStateChanged();
    }
}

void MusicController::setMiniDismissed(bool dismissed) {
    if (m_miniDismissed != dismissed) {
        m_miniDismissed = dismissed;
        emit uiStateChanged();
    }
}

void MusicController::setOnboardingDialogOpen(bool open) {
    if (m_onboardingDialogOpen != open) {
        m_onboardingDialogOpen = open;
        if (!open) {
            m_onboardingPromptedThisSession = true;
        }
        emit uiStateChanged();
    }
}

void MusicController::openOnboardingDialog(bool onlyIfNeeded) {
    if (onlyIfNeeded) {
        if (!m_needsOnboarding || m_onboardingPromptedThisSession) return;
        m_onboardingPromptedThisSession = true;
    }
    setOnboardingDialogOpen(true);
    if (m_api && m_sessionProfileId > 0) {
        const QString expectedUser = m_sessionUser;
        const int expectedPid = m_sessionProfileId;
        m_api->requestMusicJson("GET", QStringLiteral("/api/music/onboarding"), QJsonValue(), nullptr,
                                [this, expectedUser, expectedPid](const QVariant& data, const QString& err) {
            if (!err.isEmpty() || m_sessionUser != expectedUser || m_sessionProfileId != expectedPid) return;
            const QVariantMap st = data.toMap();
            QStringList langs;
            for (const QVariant& lv : st.value(QStringLiteral("languages")).toList()) {
                const QString ls = lv.toString().trimmed();
                if (!ls.isEmpty()) langs << ls;
            }
            if (!langs.isEmpty()) {
                m_onboardingSavedLanguages = langs;
            }
            m_onboardingSavedArtists = st.value(QStringLiteral("artists")).toList();
            emit onboardingChanged();

            QStringList seedIds;
            for (const QVariant& av : m_onboardingSavedArtists) {
                const QString aid = av.toMap().value(QStringLiteral("id")).toString();
                if (!aid.isEmpty()) seedIds << aid;
            }
            loadOnboardingCatalog(m_onboardingSavedLanguages, QString(), seedIds);
        }, this);
        if (m_onboardingCatalog.isEmpty()) {
            loadOnboardingCatalog(m_onboardingSavedLanguages, QString(), QStringList());
        }
    }
}

void MusicController::loadOnboardingCatalog(const QStringList& langs, const QString& query, const QStringList& seedArtistIds) {
    if (!m_api || m_sessionProfileId <= 0) return;
    m_onboardingLoading = true;
    emit onboardingChanged();

    QUrlQuery uq;
    if (!langs.isEmpty()) uq.addQueryItem(QStringLiteral("langs"), langs.join(QLatin1Char(',')));
    if (!query.trimmed().isEmpty()) uq.addQueryItem(QStringLiteral("q"), query.trimmed());
    if (!seedArtistIds.isEmpty()) uq.addQueryItem(QStringLiteral("seed_artist_ids"), seedArtistIds.mid(0, 3).join(QLatin1Char(',')));

    const QString expectedUser = m_sessionUser;
    const int expectedPid = m_sessionProfileId;
    m_api->requestMusicJson("GET", QStringLiteral("/api/music/onboarding/catalog?") + uq.toString(QUrl::FullyEncoded),
                            QJsonValue(), &m_onboardingSeq, [this, expectedUser, expectedPid](const QVariant& data, const QString& err) {
        if (m_sessionUser != expectedUser || m_sessionProfileId != expectedPid) return;
        m_onboardingLoading = false;
        if (err.isEmpty()) {
            m_onboardingCatalog = data.toMap().value(QStringLiteral("artists")).toList();
        }
        emit onboardingChanged();
    }, this);
}

void MusicController::submitOnboarding(const QStringList& langs, const QVariantList& artists, bool skipped) {
    if (!m_api || m_sessionProfileId <= 0) return;
    QJsonObject body;
    body.insert(QStringLiteral("skipped"), skipped);

    QJsonArray lArr;
    for (const QString& l : langs) {
        if (!l.trimmed().isEmpty()) lArr.append(l.trimmed());
    }
    body.insert(QStringLiteral("languages"), lArr);

    QJsonArray aArr;
    for (const QVariant& av : artists) {
        const QVariantMap am = av.toMap();
        if (am.value(QStringLiteral("id")).toString().isEmpty()) continue;
        QJsonObject ao;
        ao.insert(QStringLiteral("id"), am.value(QStringLiteral("id")).toString());
        ao.insert(QStringLiteral("name"), am.value(QStringLiteral("name")).toString());
        ao.insert(QStringLiteral("image_url"), am.value(QStringLiteral("image_url")).toString());
        ao.insert(QStringLiteral("language"), am.value(QStringLiteral("language")).toString());
        aArr.append(ao);
    }
    body.insert(QStringLiteral("artists"), aArr);

    const QString expectedUser = m_sessionUser;
    const int expectedPid = m_sessionProfileId;
    m_api->requestMusicJson("POST", QStringLiteral("/api/music/onboarding"), body, nullptr,
                            [this, skipped, count = artists.size(), expectedUser, expectedPid](const QVariant&, const QString& err) {
        if (m_sessionUser != expectedUser || m_sessionProfileId != expectedPid) return;
        if (!err.isEmpty()) {
            emit toastRequested(err);
            return;
        }
        m_needsOnboarding = false;
        m_onboardingDialogOpen = false;
        m_onboardingPromptedThisSession = true;
        emit uiStateChanged();
        emit homeChanged();
        loadHome(true);
        loadLibrary();
        emit toastRequested(skipped ? QStringLiteral("Skipped taste setup \u2014 open Tune Taste anytime")
                                    : QStringLiteral("Saved %1 favorite artists & refreshed your Mixes").arg(count));
    }, this);
}

QVariantList MusicController::eqBands() const {
    QVariantList out;
    for (double v : m_eqBands) out.append(v);
    return out;
}

QStringList MusicController::eqPresetNames() const {
    return {
        QStringLiteral("Flat"),
        QStringLiteral("Aurora Deep Bass"),
        QStringLiteral("Bass Boost"),
        QStringLiteral("Vocal"),
        QStringLiteral("Late Night"),
        QStringLiteral("Pop"),
        QStringLiteral("Rock"),
        QStringLiteral("Acoustic"),
        QStringLiteral("Electronic"),
        QStringLiteral("Jazz"),
    };
}

QList<double> MusicController::presetGains(const QString& presetName) {
    if (presetName == QStringLiteral("Aurora Deep Bass")) return {6, 5, 3, 1, 0, -1, 1, 2, 3, 2};
    if (presetName == QStringLiteral("Bass Boost")) return {6, 5, 4, 2, 0, 0, 0, 1, 2, 2};
    if (presetName == QStringLiteral("Vocal")) return {-2, -2, -1, 1, 4, 5, 4, 2, 0, -1};
    if (presetName == QStringLiteral("Late Night")) return {3, 2, 1, 0, -1, 0, 1, 2, 3, 2};
    if (presetName == QStringLiteral("Pop")) return {-1, 1, 3, 4, 2, 0, 1, 2, 3, 2};
    if (presetName == QStringLiteral("Rock")) return {4, 3, 1, -1, -2, 0, 2, 4, 5, 4};
    if (presetName == QStringLiteral("Acoustic")) return {3, 2, 1, 2, 3, 2, 3, 3, 2, 1};
    if (presetName == QStringLiteral("Electronic")) return {5, 4, 2, 0, -2, 1, 2, 4, 5, 4};
    if (presetName == QStringLiteral("Jazz")) return {3, 2, 1, 2, -1, -1, 0, 2, 3, 3};
    return {0, 0, 0, 0, 0, 0, 0, 0, 0, 0};
}

QVariantList MusicController::offlineTracks() const {
    QVariantList list;
    for (auto it = m_offlineIndex.constBegin(); it != m_offlineIndex.constEnd(); ++it) {
        QVariantMap item = it.value().toMap();
        if (QFile::exists(item.value(QStringLiteral("local_path")).toString())) {
            list.append(item);
        }
    }
    std::sort(list.begin(), list.end(), [](const QVariant& a, const QVariant& b) {
        return a.toMap().value(QStringLiteral("downloaded_at")).toLongLong() >
               b.toMap().value(QStringLiteral("downloaded_at")).toLongLong();
    });
    return list;
}

QString MusicController::bestImageUrl(const QVariant& imagesVar) {
    if (imagesVar.typeId() == QMetaType::QString) {
        return normalizeImageUrlString(imagesVar.toString());
    }
    const QVariantList arr = imagesVar.toList();
    if (arr.isEmpty()) return {};
    QString fallback;
    for (const QVariant& item : arr) {
        if (item.typeId() == QMetaType::QString) {
            fallback = normalizeImageUrlString(item.toString());
            continue;
        }
        const QVariantMap m = item.toMap();
        const QString u = normalizeImageUrlString(m.value(QStringLiteral("url")).toString());
        if (u.isEmpty()) continue;
        fallback = u;
        const QString q = m.value(QStringLiteral("quality")).toString();
        if (q.contains(QStringLiteral("500"))) return u;
    }
    return fallback;
}

QVariantMap MusicController::normalizeSong(const QVariantMap& raw, const AuroraApiClient* api) {
    QVariantMap out = raw;
    const QString id = raw.value(QStringLiteral("id")).toString().trimmed();

    QString artistStr = raw.value(QStringLiteral("artist")).toString().trimmed();
    QString primaryArtistId;
    QString primaryArtistImage;
    const QVariantMap artistsMap = raw.value(QStringLiteral("artists")).toMap();
    auto joinNames = [&](const QVariantList& arr) {
        QStringList names;
        for (const QVariant& v : arr) {
            const QVariantMap a = v.toMap();
            const QString n = a.value(QStringLiteral("name")).toString().trimmed();
            if (!n.isEmpty()) names << n;
            if (primaryArtistId.isEmpty() && !a.value(QStringLiteral("id")).toString().isEmpty()) {
                primaryArtistId = a.value(QStringLiteral("id")).toString();
                primaryArtistImage = bestImageUrl(a.value(QStringLiteral("image")));
            }
        }
        return names.join(QStringLiteral(", "));
    };
    if (artistStr.isEmpty()) {
        artistStr = joinNames(artistsMap.value(QStringLiteral("primary")).toList());
        if (artistStr.isEmpty()) {
            artistStr = joinNames(artistsMap.value(QStringLiteral("all")).toList());
        }
    } else if (primaryArtistId.isEmpty()) {
        joinNames(artistsMap.value(QStringLiteral("primary")).toList());
    }
    if (artistStr.isEmpty()) artistStr = QStringLiteral("Aurora Artist");

    QString albumName = raw.value(QStringLiteral("album_name")).toString().trimmed();
    QString albumId = raw.value(QStringLiteral("album_id")).toString().trimmed();
    if (raw.value(QStringLiteral("album")).metaType().id() == QMetaType::QVariantMap) {
        const QVariantMap alb = raw.value(QStringLiteral("album")).toMap();
        if (albumName.isEmpty()) albumName = alb.value(QStringLiteral("name")).toString().trimmed();
        if (albumId.isEmpty()) albumId = alb.value(QStringLiteral("id")).toString().trimmed();
    } else if (albumName.isEmpty()) {
        albumName = raw.value(QStringLiteral("album")).toString().trimmed();
    }

    QString cover = normalizeImageUrlString(raw.value(QStringLiteral("cover")).toString());
    if (cover.isEmpty()) cover = bestImageUrl(raw.value(QStringLiteral("image")));

    const double durSec = raw.contains(QStringLiteral("duration_sec"))
                              ? raw.value(QStringLiteral("duration_sec")).toDouble()
                              : raw.value(QStringLiteral("duration")).toDouble();

    QVariantMap bitrateUrls;
    for (const QVariant& dv : raw.value(QStringLiteral("download_url")).toList()) {
        const QVariantMap dm = dv.toMap();
        const QString q = dm.value(QStringLiteral("quality")).toString().trimmed();
        const QString u = dm.value(QStringLiteral("url")).toString().trimmed();
        if (!q.isEmpty() && !u.isEmpty()) {
            bitrateUrls.insert(q, u);
        }
    }

    const QString rawProxy = raw.value(QStringLiteral("proxy_url")).toString().trimmed();
    const QString proxyUrl = api ? api->buildMusicStreamUrl(id, rawProxy) : rawProxy;

    out.insert(QStringLiteral("id"), id);
    out.insert(QStringLiteral("name"), raw.value(QStringLiteral("name")).toString().isEmpty()
                                           ? raw.value(QStringLiteral("title")).toString()
                                           : raw.value(QStringLiteral("name")).toString());
    out.insert(QStringLiteral("artist"), artistStr);
    out.insert(QStringLiteral("primary_artist_id"), primaryArtistId);
    out.insert(QStringLiteral("primary_artist_image"), primaryArtistImage);
    out.insert(QStringLiteral("album_name"), albumName);
    out.insert(QStringLiteral("album_id"), albumId);
    out.insert(QStringLiteral("cover"), cover);
    out.insert(QStringLiteral("duration_sec"), durSec);
    out.insert(QStringLiteral("bitrate_urls"), bitrateUrls);
    out.insert(QStringLiteral("proxy_stream_url"), proxyUrl);
    if (!raw.value(QStringLiteral("reason")).toString().trimmed().isEmpty()) {
        out.insert(QStringLiteral("reason"), raw.value(QStringLiteral("reason")).toString().trimmed());
    }
    return out;
}

QVariantMap MusicController::stripToServerSong(const QVariantMap& song) {
    QVariantMap clean;
    for (const QString& key : {QStringLiteral("id"), QStringLiteral("source"), QStringLiteral("name"),
                               QStringLiteral("type"), QStringLiteral("year"), QStringLiteral("release_date"),
                               QStringLiteral("duration"), QStringLiteral("label"), QStringLiteral("explicit_content"),
                               QStringLiteral("play_count"), QStringLiteral("language"), QStringLiteral("has_lyrics"),
                               QStringLiteral("lyrics_id"), QStringLiteral("url"), QStringLiteral("copyright"),
                               QStringLiteral("album"), QStringLiteral("artists"), QStringLiteral("image"),
                               QStringLiteral("download_url"), QStringLiteral("proxy_url")}) {
        if (song.contains(key)) clean.insert(key, song.value(key));
    }
    if (!clean.contains(QStringLiteral("duration")) && song.contains(QStringLiteral("duration_sec"))) {
        clean.insert(QStringLiteral("duration"), song.value(QStringLiteral("duration_sec")).toInt());
    }
    return clean;
}

QVariantList MusicController::parseSyncedLyrics(const QString& lrcText) {
    QVariantList result;
    if (lrcText.trimmed().isEmpty()) return result;

    static const QRegularExpression tagRe(QStringLiteral("\\[(\\d{1,3}):(\\d{2})(?:\\.(\\d{1,3}))?\\]"));
    const QStringList rawLines = lrcText.split(QRegularExpression(QStringLiteral("\\r?\\n")));
    for (const QString& rawLine : rawLines) {
        QList<qint64> stamps;
        QRegularExpressionMatchIterator it = tagRe.globalMatch(rawLine);
        int lastEnd = 0;
        while (it.hasNext()) {
            const QRegularExpressionMatch m = it.next();
            const qint64 mins = m.captured(1).toLongLong();
            const qint64 secs = m.captured(2).toLongLong();
            QString fracStr = m.captured(3);
            qint64 ms = 0;
            if (fracStr.length() == 1) ms = fracStr.toLongLong() * 100;
            else if (fracStr.length() == 2) ms = fracStr.toLongLong() * 10;
            else if (fracStr.length() >= 3) ms = fracStr.left(3).toLongLong();
            stamps.append((mins * 60 + secs) * 1000 + ms);
            lastEnd = qMax(lastEnd, m.capturedEnd());
        }
        if (stamps.isEmpty()) continue;
        const QString lyric = rawLine.mid(lastEnd).trimmed();
        if (lyric.isEmpty()) continue;
        for (qint64 ts : stamps) {
            QVariantMap cue;
            cue.insert(QStringLiteral("time_ms"), ts);
            cue.insert(QStringLiteral("text"), lyric);
            result.append(cue);
        }
    }
    std::sort(result.begin(), result.end(), [](const QVariant& a, const QVariant& b) {
        return a.toMap().value(QStringLiteral("time_ms")).toLongLong() <
               b.toMap().value(QStringLiteral("time_ms")).toLongLong();
    });
    return result;
}

int MusicController::findActiveLyricIndex(const QVariantList& lines, qint64 positionMs) {
    if (lines.isEmpty()) return -1;
    int active = -1;
    for (int i = 0; i < lines.size(); ++i) {
        const qint64 ts = lines.at(i).toMap().value(QStringLiteral("time_ms")).toLongLong();
        if (ts <= positionMs + 120) {
            active = i;
        } else {
            break;
        }
    }
    return active;
}

int MusicController::activeLyricIndex() const {
    return findActiveLyricIndex(m_lyricsLines, static_cast<qint64>(position() * 1000.0));
}

void MusicController::clearSessionData(bool clearTimers) {
    ++m_homeSeq;
    ++m_searchSeq;
    ++m_detailSeq;
    ++m_lyricsSeq;
    ++m_onboardingSeq;
    m_audioLoadedForCurrent = false;
    m_player->stop();
    if (clearTimers) {
        m_resumeDebounce.stop();
        m_pendingServerSync = false;
        m_sleepCountdown.stop();
        m_sleepTimerMode = QStringLiteral("off");
        m_sleepRemainingSec = 0;
    }
    m_homeLoading = false;
    m_homeLoaded = false;
    m_searchLoading = false;
    m_detailLoading = false;
    m_lyricsLoading = false;
    m_onboardingLoading = false;
    m_currentTrack.clear();
    m_queue.clear();
    m_queueIndex = -1;
    m_candidates.clear();
    m_candidateIdx = 0;
    m_hasSavedResume = false;
    m_restoredPosSec = 0.0;
    m_localUpdatedMs = 0;
    m_expandedStage = false;
    m_miniDismissed = false;
    m_onboardingDialogOpen = false;
    m_needsOnboarding = false;
    m_onboardingPromptedThisSession = false;
    m_onboardingCatalog.clear();
    m_onboardingSavedLanguages.clear();
    m_onboardingSavedArtists.clear();
    m_radioSeeded = false;
    m_prefetchedForId.clear();
    m_prebufferedNextKey.clear();
    m_engagedSongId.clear();
    m_consecutiveEarlySkips = 0;
    m_sessionSkippedIds.clear();
    m_homeData.clear();
    m_likes.clear();
    m_likedIds.clear();
    m_history.clear();
    m_playlists.clear();
    m_following.clear();
    m_blocked.clear();
    m_searchHistory.clear();
    m_analytics.clear();
    m_searchQuery.clear();
    m_searchResults.clear();
    m_detailType.clear();
    m_detailData.clear();
    m_lyricsSynced = false;
    m_lyricsLines.clear();
    m_lyricsPlain.clear();
    m_lyricsSource.clear();
    m_lyricsSongId.clear();
}

void MusicController::handleSessionState(bool authenticated, const QString& username, int profileId) {
    const bool userOrProfileChanged = (m_sessionUser != username) || (m_sessionProfileId != profileId);
    if (userOrProfileChanged && hasTrack() && m_sessionProfileId > 0) {
        flushResumeSave(false);
    }
    m_sessionUser = username;
    m_sessionProfileId = profileId;

    auto emitAllCleared = [this](bool includeSettings) {
        emit playbackStateChanged();
        emit progressChanged();
        if (includeSettings) emit settingsChanged();
        emit queueChanged();
        emit uiStateChanged();
        emit onboardingChanged();
        emit homeChanged();
        emit libraryChanged();
        emit analyticsChanged();
        emit searchChanged();
        emit detailChanged();
        emit lyricsChanged();
    };

    if (!authenticated || profileId <= 0) {
        clearSessionData(true);
        emitAllCleared(true);
        return;
    }

    if (userOrProfileChanged) {
        clearSessionData(false);
        loadLocalResumeState();
        emitAllCleared(false);
    }

    if (m_api) {
        m_api->requestMusicJson("GET", QStringLiteral("/api/music/library/now-playing"), QJsonValue(), nullptr,
                                [this, expectedUser = username, expectedPid = profileId](const QVariant& data, const QString& err) {
            if (!err.isEmpty() || m_sessionUser != expectedUser || m_sessionProfileId != expectedPid) return;
            const QVariantMap np = data.toMap();
            const QVariantMap song = np.value(QStringLiteral("song")).toMap();
            if (song.isEmpty()) return;
            const qint64 serverMs = QDateTime::fromString(np.value(QStringLiteral("updated_at")).toString(), Qt::ISODate).toMSecsSinceEpoch();
            if (!m_audioLoadedForCurrent && (!hasTrack() || serverMs > m_localUpdatedMs + 3000)) {
                applyRestoredSnapshot(song, np.value(QStringLiteral("queue")).toList(),
                                      np.value(QStringLiteral("position_sec")).toInt(), serverMs);
            }
        }, this);
    }
    loadHome(userOrProfileChanged);
    loadLibrary();
}

void MusicController::pauseForExternalVideo() {
    if (playing()) {
        m_player->setPaused(true);
        flushResumeSave(true);
    }
}

void MusicController::loadHome(bool force) {
    if (!m_api || m_sessionProfileId <= 0) return;
    if (m_homeLoading && !force) return;
    m_homeLoading = true;
    emit homeChanged();

    const QString expectedUser = m_sessionUser;
    const int expectedPid = m_sessionProfileId;
    m_api->requestMusicJson("GET", QStringLiteral("/api/music/home"), QJsonValue(), &m_homeSeq,
                            [this, expectedUser, expectedPid](const QVariant& data, const QString& err) {
        if (m_sessionUser != expectedUser || m_sessionProfileId != expectedPid) return;
        m_homeLoading = false;
        if (!err.isEmpty()) {
            emit homeChanged();
            return;
        }
        QVariantMap feed = data.toMap();
        auto normSongs = [this](const QVariantList& arr) {
            QVariantList out;
            out.reserve(arr.size());
            for (const QVariant& v : arr) {
                QVariantMap s = normalizeSong(v.toMap(), m_api.data());
                s.insert(QStringLiteral("offline_downloaded"), isSongDownloaded(s.value(QStringLiteral("id")).toString()));
                out.append(s);
            }
            return out;
        };
        auto normCollections = [](const QVariantList& arr) {
            QVariantList out;
            out.reserve(arr.size());
            for (const QVariant& v : arr) {
                QVariantMap m = v.toMap();
                m.insert(QStringLiteral("cover"), bestImageUrl(m.value(QStringLiteral("image"))));
                out.append(m);
            }
            return out;
        };

        feed.insert(QStringLiteral("jump_back_in"), normSongs(feed.value(QStringLiteral("jump_back_in")).toList()));
        feed.insert(QStringLiteral("trending"), normSongs(feed.value(QStringLiteral("trending")).toList()));
        feed.insert(QStringLiteral("charts"), normCollections(feed.value(QStringLiteral("charts")).toList()));
        feed.insert(QStringLiteral("playlists"), normCollections(feed.value(QStringLiteral("playlists")).toList()));
        feed.insert(QStringLiteral("albums"), normCollections(feed.value(QStringLiteral("albums")).toList()));

        QVariantList mixes;
        for (const QVariant& mv : feed.value(QStringLiteral("daily_mixes")).toList()) {
            QVariantMap mix = mv.toMap();
            const QVariantList mixSongs = normSongs(mix.value(QStringLiteral("songs")).toList());
            mix.insert(QStringLiteral("songs"), mixSongs);
            QString cover;
            const QVariantList imgs = mix.value(QStringLiteral("cover_images")).toList();
            if (!imgs.isEmpty()) cover = normalizeImageUrlString(imgs.first().toString());
            if (cover.isEmpty() && !mixSongs.isEmpty()) cover = mixSongs.first().toMap().value(QStringLiteral("cover")).toString();
            mix.insert(QStringLiteral("cover"), cover);
            mixes.append(mix);
        }
        feed.insert(QStringLiteral("daily_mixes"), mixes);

        const QVariantMap cont = feed.value(QStringLiteral("continue_listening")).toMap();
        const QVariantMap contSong = cont.value(QStringLiteral("song")).toMap();
        if (!contSong.isEmpty() && !m_audioLoadedForCurrent && !hasTrack()) {
            const qint64 serverMs = QDateTime::fromString(cont.value(QStringLiteral("updated_at")).toString(), Qt::ISODate).toMSecsSinceEpoch();
            applyRestoredSnapshot(contSong, cont.value(QStringLiteral("queue")).toList(),
                                  cont.value(QStringLiteral("position_sec")).toInt(), serverMs);
        }

        m_homeData = feed;
        m_homeLoaded = true;
        m_needsOnboarding = feed.value(QStringLiteral("needs_onboarding")).toBool();
        if (feed.contains(QStringLiteral("stats"))) {
            m_analytics = feed.value(QStringLiteral("stats")).toMap();
            emit analyticsChanged();
        }
        emit homeChanged();
    }, this);
}

void MusicController::loadLibrary() {
    if (!m_api || m_sessionProfileId <= 0) return;

    const QString expectedUser = m_sessionUser;
    const int expectedPid = m_sessionProfileId;
    m_api->requestMusicJson("GET", QStringLiteral("/api/music/library/likes?limit=100"), QJsonValue(), nullptr,
                            [this, expectedUser, expectedPid](const QVariant& data, const QString& err) {
        if (!err.isEmpty() || m_sessionUser != expectedUser || m_sessionProfileId != expectedPid) return;
        QVariantList out;
        m_likedIds.clear();
        for (const QVariant& v : data.toList()) {
            QVariantMap s = normalizeSong(v.toMap(), m_api.data());
            s.insert(QStringLiteral("is_liked"), true);
            m_likedIds.insert(s.value(QStringLiteral("id")).toString());
            out.append(s);
        }
        m_likes = out;
        refreshLikedFlagsOnModels();
        emit libraryChanged();
        emit playbackStateChanged();
    }, this);

    m_api->requestMusicJson("GET", QStringLiteral("/api/music/library/history?limit=40"), QJsonValue(), nullptr,
                            [this, expectedUser, expectedPid](const QVariant& data, const QString& err) {
        if (!err.isEmpty() || m_sessionUser != expectedUser || m_sessionProfileId != expectedPid) return;
        QVariantList out;
        for (const QVariant& v : data.toList()) out.append(normalizeSong(v.toMap(), m_api.data()));
        m_history = out;
        emit libraryChanged();
    }, this);

    m_api->requestMusicJson("GET", QStringLiteral("/api/music/library/playlists"), QJsonValue(), nullptr,
                            [this, expectedUser, expectedPid](const QVariant& data, const QString& err) {
        if (!err.isEmpty() || m_sessionUser != expectedUser || m_sessionProfileId != expectedPid) return;
        QVariantList out;
        for (const QVariant& v : data.toList()) {
            QVariantMap p = v.toMap();
            const QVariantList covs = p.value(QStringLiteral("cover_images")).toList();
            if (!covs.isEmpty()) p.insert(QStringLiteral("cover"), normalizeImageUrlString(covs.first().toString()));
            out.append(p);
        }
        m_playlists = out;
        emit libraryChanged();
    }, this);

    m_api->requestMusicJson("GET", QStringLiteral("/api/music/library/following"), QJsonValue(), nullptr,
                            [this, expectedUser, expectedPid](const QVariant& data, const QString& err) {
        if (!err.isEmpty() || m_sessionUser != expectedUser || m_sessionProfileId != expectedPid) return;
        m_following = data.toList();
        emit libraryChanged();
    }, this);

    m_api->requestMusicJson("GET", QStringLiteral("/api/music/library/blocked"), QJsonValue(), nullptr,
                            [this, expectedUser, expectedPid](const QVariant& data, const QString& err) {
        if (!err.isEmpty() || m_sessionUser != expectedUser || m_sessionProfileId != expectedPid) return;
        m_blocked = data.toList();
        emit libraryChanged();
    }, this);

    m_api->requestMusicJson("GET", QStringLiteral("/api/music/library/search-history"), QJsonValue(), nullptr,
                            [this, expectedUser, expectedPid](const QVariant& data, const QString& err) {
        if (!err.isEmpty() || m_sessionUser != expectedUser || m_sessionProfileId != expectedPid) return;
        m_searchHistory = data.toList();
        emit libraryChanged();
    }, this);
}

void MusicController::loadAnalytics(int days) {
    if (!m_api || m_sessionProfileId <= 0) return;
    const QString expectedUser = m_sessionUser;
    const int expectedPid = m_sessionProfileId;
    m_api->requestMusicJson("GET", QStringLiteral("/api/music/analytics?days=%1").arg(qBound(1, days, 365)),
                            QJsonValue(), nullptr, [this, expectedUser, expectedPid](const QVariant& data, const QString& err) {
        if (!err.isEmpty() || m_sessionUser != expectedUser || m_sessionProfileId != expectedPid) return;
        m_analytics = data.toMap();
        emit analyticsChanged();
    }, this);
}

void MusicController::search(const QString& query, bool saveToHistory) {
    const QString trimmed = query.trimmed();
    m_searchQuery = trimmed;
    if (trimmed.isEmpty()) {
        clearSearch();
        return;
    }
    if (!m_api) return;

    m_searchLoading = true;
    emit searchChanged();

    const QString enc = QString::fromUtf8(QUrl::toPercentEncoding(trimmed));
    const QString songsPath = QStringLiteral("/api/music/search/songs?q=%1&limit=30&page=1%2")
                                  .arg(enc, saveToHistory ? QStringLiteral("&save=1") : QString());
    const QString allPath = QStringLiteral("/api/music/search?q=%1").arg(enc);
    const quint64 seqExpected = ++m_searchSeq;

    const QString expectedUser = m_sessionUser;
    const int expectedPid = m_sessionProfileId;
    m_api->requestMusicJson("GET", songsPath, QJsonValue(), nullptr,
                            [this, seqExpected, saveToHistory, expectedUser, expectedPid](const QVariant& data, const QString& err) {
        if (seqExpected != m_searchSeq || m_sessionUser != expectedUser || m_sessionProfileId != expectedPid) return;
        m_searchLoading = false;
        if (!err.isEmpty()) {
            emit toastRequested(err);
            emit searchChanged();
            return;
        }
        const QVariantMap res = data.toMap();
        QVariantList songs;
        for (const QVariant& v : res.value(QStringLiteral("results")).toList()) {
            QVariantMap s = normalizeSong(v.toMap(), m_api.data());
            if (m_likedIds.contains(s.value(QStringLiteral("id")).toString())) {
                s.insert(QStringLiteral("is_liked"), true);
            }
            songs.append(s);
        }
        m_searchResults.insert(QStringLiteral("songs"), songs);
        emit searchChanged();
        if (saveToHistory) {
            m_api->requestMusicJson("GET", QStringLiteral("/api/music/library/search-history"), QJsonValue(), nullptr,
                                    [this, expectedUser, expectedPid](const QVariant& hist, const QString& hErr) {
                if (hErr.isEmpty() && m_sessionUser == expectedUser && m_sessionProfileId == expectedPid) {
                    m_searchHistory = hist.toList();
                    emit libraryChanged();
                }
            }, this);
        }
    }, this);

    m_api->requestMusicJson("GET", allPath, QJsonValue(), nullptr, [this, seqExpected, expectedUser, expectedPid](const QVariant& data, const QString& err) {
        if (seqExpected != m_searchSeq || !err.isEmpty() || m_sessionUser != expectedUser || m_sessionProfileId != expectedPid) return;
        const QVariantMap res = data.toMap();
        auto extractHits = [](const QVariantMap& cat) {
            QVariantList out;
            for (const QVariant& v : cat.value(QStringLiteral("results")).toList()) {
                QVariantMap h = v.toMap();
                h.insert(QStringLiteral("cover"), bestImageUrl(h.value(QStringLiteral("image"))));
                out.append(h);
            }
            return out;
        };
        m_searchResults.insert(QStringLiteral("albums"), extractHits(res.value(QStringLiteral("albums")).toMap()));
        m_searchResults.insert(QStringLiteral("artists"), extractHits(res.value(QStringLiteral("artists")).toMap()));
        m_searchResults.insert(QStringLiteral("playlists"), extractHits(res.value(QStringLiteral("playlists")).toMap()));
        emit searchChanged();
    }, this);
}

void MusicController::clearSearch() {
    ++m_searchSeq;
    m_searchQuery.clear();
    m_searchLoading = false;
    m_searchResults.clear();
    emit searchChanged();
}

void MusicController::deleteSearchHistoryQuery(const QString& query) {
    if (!m_api) return;
    QString path = QStringLiteral("/api/music/library/search-history");
    if (!query.trimmed().isEmpty()) {
        path += QStringLiteral("?q=") + QString::fromUtf8(QUrl::toPercentEncoding(query.trimmed()));
    }
    const QString expectedUser = m_sessionUser;
    const int expectedPid = m_sessionProfileId;
    m_api->requestMusicJson("DELETE", path, QJsonValue(), nullptr, [this, query, expectedUser, expectedPid](const QVariant&, const QString& err) {
        if (!err.isEmpty() || m_sessionUser != expectedUser || m_sessionProfileId != expectedPid) return;
        if (query.trimmed().isEmpty()) {
            m_searchHistory.clear();
        } else {
            m_searchHistory.removeIf([&query](const QVariant& v) { return v.toString() == query.trimmed(); });
        }
        emit libraryChanged();
    }, this);
}

void MusicController::openAlbum(const QString& albumId) {
    if (!m_api || albumId.trimmed().isEmpty()) return;
    m_detailType = QStringLiteral("album");
    m_detailData.clear();
    m_detailLoading = true;
    emit detailChanged();
    const QString expectedUser = m_sessionUser;
    const int expectedPid = m_sessionProfileId;
    m_api->requestMusicJson("GET", QStringLiteral("/api/music/albums/") + QString::fromUtf8(QUrl::toPercentEncoding(albumId)),
                            QJsonValue(), &m_detailSeq, [this, expectedUser, expectedPid](const QVariant& data, const QString& err) {
        if (m_sessionUser != expectedUser || m_sessionProfileId != expectedPid) return;
        m_detailLoading = false;
        if (!err.isEmpty()) {
            emit toastRequested(err);
            emit detailChanged();
            return;
        }
        QVariantMap al = data.toMap();
        al.insert(QStringLiteral("cover"), bestImageUrl(al.value(QStringLiteral("image"))));
        QVariantList songs;
        for (const QVariant& v : al.value(QStringLiteral("songs")).toList()) songs.append(normalizeSong(v.toMap(), m_api.data()));
        al.insert(QStringLiteral("songs"), songs);
        m_detailData = al;
        emit detailChanged();
    }, this);
}

void MusicController::openArtist(const QString& artistId) {
    if (!m_api || artistId.trimmed().isEmpty()) return;
    m_detailType = QStringLiteral("artist");
    m_detailData.clear();
    m_detailLoading = true;
    emit detailChanged();
    const QString expectedUser = m_sessionUser;
    const int expectedPid = m_sessionProfileId;
    m_api->requestMusicJson("GET", QStringLiteral("/api/music/artists/") + QString::fromUtf8(QUrl::toPercentEncoding(artistId)),
                            QJsonValue(), &m_detailSeq, [this, expectedUser, expectedPid](const QVariant& data, const QString& err) {
        if (m_sessionUser != expectedUser || m_sessionProfileId != expectedPid) return;
        m_detailLoading = false;
        if (!err.isEmpty()) {
            emit toastRequested(err);
            emit detailChanged();
            return;
        }
        QVariantMap ar = data.toMap();
        ar.insert(QStringLiteral("cover"), bestImageUrl(ar.value(QStringLiteral("image"))));
        QVariantList topSongs, albums;
        for (const QVariant& v : ar.value(QStringLiteral("top_songs")).toList()) topSongs.append(normalizeSong(v.toMap(), m_api.data()));
        for (const QVariant& v : ar.value(QStringLiteral("top_albums")).toList()) {
            QVariantMap m = v.toMap();
            m.insert(QStringLiteral("cover"), bestImageUrl(m.value(QStringLiteral("image"))));
            albums.append(m);
        }
        ar.insert(QStringLiteral("top_songs"), topSongs);
        ar.insert(QStringLiteral("top_albums"), albums);
        m_detailData = ar;
        emit detailChanged();
    }, this);
}

void MusicController::openCatalogPlaylist(const QString& playlistId) {
    if (!m_api || playlistId.trimmed().isEmpty()) return;
    m_detailType = QStringLiteral("playlist");
    m_detailData.clear();
    m_detailLoading = true;
    emit detailChanged();
    const QString expectedUser = m_sessionUser;
    const int expectedPid = m_sessionProfileId;
    m_api->requestMusicJson("GET", QStringLiteral("/api/music/playlists/") + QString::fromUtf8(QUrl::toPercentEncoding(playlistId)),
                            QJsonValue(), &m_detailSeq, [this, expectedUser, expectedPid](const QVariant& data, const QString& err) {
        if (m_sessionUser != expectedUser || m_sessionProfileId != expectedPid) return;
        m_detailLoading = false;
        if (!err.isEmpty()) {
            emit toastRequested(err);
            emit detailChanged();
            return;
        }
        QVariantMap pl = data.toMap();
        pl.insert(QStringLiteral("cover"), bestImageUrl(pl.value(QStringLiteral("image"))));
        QVariantList songs;
        for (const QVariant& v : pl.value(QStringLiteral("songs")).toList()) songs.append(normalizeSong(v.toMap(), m_api.data()));
        pl.insert(QStringLiteral("songs"), songs);
        m_detailData = pl;
        emit detailChanged();
    }, this);
}

void MusicController::openUserPlaylist(qint64 playlistId) {
    if (!m_api || playlistId <= 0) return;
    m_detailType = QStringLiteral("user_playlist");
    m_detailData.clear();
    m_detailLoading = true;
    emit detailChanged();
    const QString expectedUser = m_sessionUser;
    const int expectedPid = m_sessionProfileId;
    m_api->requestMusicJson("GET", QStringLiteral("/api/music/library/playlists/%1").arg(playlistId),
                            QJsonValue(), &m_detailSeq, [this, expectedUser, expectedPid](const QVariant& data, const QString& err) {
        if (m_sessionUser != expectedUser || m_sessionProfileId != expectedPid) return;
        m_detailLoading = false;
        if (!err.isEmpty()) {
            emit toastRequested(err);
            emit detailChanged();
            return;
        }
        QVariantMap pl = data.toMap();
        QVariantList songs;
        for (const QVariant& v : pl.value(QStringLiteral("songs")).toList()) songs.append(normalizeSong(v.toMap(), m_api.data()));
        pl.insert(QStringLiteral("songs"), songs);
        QString cover;
        const QVariantList covs = pl.value(QStringLiteral("cover_images")).toList();
        if (!covs.isEmpty()) cover = normalizeImageUrlString(covs.first().toString());
        if (cover.isEmpty() && !songs.isEmpty()) cover = songs.first().toMap().value(QStringLiteral("cover")).toString();
        pl.insert(QStringLiteral("cover"), cover);
        m_detailData = pl;
        emit detailChanged();
    }, this);
}

void MusicController::openMixDetail(const QVariantMap& mixObj) {
    ++m_detailSeq;
    m_detailType = QStringLiteral("mix");
    QVariantMap pl = mixObj;
    if (!pl.contains(QStringLiteral("name")) && pl.contains(QStringLiteral("title"))) {
        pl.insert(QStringLiteral("name"), pl.value(QStringLiteral("title")));
    }
    m_detailData = pl;
    m_detailLoading = false;
    emit detailChanged();
}

void MusicController::clearDetail() {
    ++m_detailSeq;
    m_detailType.clear();
    m_detailData.clear();
    m_detailLoading = false;
    emit detailChanged();
}

QString MusicController::collectExcludeIdsCsv() const {
    QStringList ids;
    QSet<QString> seen;
    for (const QVariant& v : m_queue) {
        const QString id = v.toMap().value(QStringLiteral("id")).toString();
        if (!id.isEmpty() && !seen.contains(id)) {
            seen.insert(id);
            ids << id;
        }
    }
    for (const QString& sid : m_sessionSkippedIds) {
        if (!sid.isEmpty() && !seen.contains(sid)) {
            seen.insert(sid);
            ids << sid;
        }
    }
    if (ids.size() > 80) ids = ids.mid(0, 80);
    return ids.join(QLatin1Char(','));
}

void MusicController::requestRadioBatch(const QString& seedId, const QString& mode, bool playNextResult, bool replaceTailAfterCurrent) {
    if (!m_api || seedId.isEmpty()) return;
    QUrlQuery uq;
    uq.addQueryItem(QStringLiteral("song_id"), seedId);
    uq.addQueryItem(QStringLiteral("limit"), QStringLiteral("12"));
    if (!mode.isEmpty()) uq.addQueryItem(QStringLiteral("mode"), mode);
    const QString exCsv = collectExcludeIdsCsv();
    if (!exCsv.isEmpty()) uq.addQueryItem(QStringLiteral("exclude_ids"), exCsv);

    const QString expectedUser = m_sessionUser;
    const int expectedPid = m_sessionProfileId;
    m_api->requestMusicJson("GET", QStringLiteral("/api/music/radio/next?") + uq.toString(QUrl::FullyEncoded),
                            QJsonValue(), nullptr, [this, seedId, playNextResult, replaceTailAfterCurrent, expectedUser, expectedPid](const QVariant& data, const QString& err) {
        if (!err.isEmpty() || currentSongId() != seedId || m_sessionUser != expectedUser || m_sessionProfileId != expectedPid) return;
        if (replaceTailAfterCurrent && m_queueIndex >= 0 && m_queueIndex + 1 < m_queue.size()) {
            m_queue = m_queue.mid(0, m_queueIndex + 1);
        }
        QSet<QString> existing;
        for (const QVariant& v : m_queue) {
            existing.insert(v.toMap().value(QStringLiteral("id")).toString());
        }
        const int prevLen = m_queue.size();
        for (const QVariant& v : data.toList()) {
            const QVariantMap s = normalizeSong(v.toMap(), m_api.data());
            const QString id = s.value(QStringLiteral("id")).toString();
            if (!id.isEmpty() && !existing.contains(id) && !m_sessionSkippedIds.contains(id)) {
                existing.insert(id);
                m_queue.append(s);
            }
        }
        if (m_queue.size() > prevLen) {
            if (playNextResult) {
                playQueueIndex(prevLen);
            } else {
                emit queueChanged();
                scheduleResumeSave(true);
            }
        }
    }, this);
}

void MusicController::playSearchSong(const QVariantMap& song, const QString& queryLabel) {
    const QVariantMap norm = normalizeSong(song, m_api);
    const QString sid = norm.value(QStringLiteral("id")).toString();
    if (sid.isEmpty()) return;

    m_queue = {norm};
    m_queueIndex = 0;
    m_currentTrack = norm;
    m_hasSavedResume = false;
    m_miniDismissed = false;
    m_restoredPosSec = 0.0;
    m_radioSeeded = true;
    m_radioMode = QStringLiteral("search");
    m_prefetchedForId.clear();
    m_engagedSongId.clear();
    m_consecutiveEarlySkips = 0;
    m_playContextLabel = queryLabel.trimmed().isEmpty()
                             ? QStringLiteral("Taste Radio \u2022 ") + norm.value(QStringLiteral("name")).toString()
                             : QStringLiteral("Taste Radio \u2022 ") + queryLabel.trimmed();

    emit uiStateChanged();
    emit queueChanged();
    emit playbackStateChanged();
    startTrackCandidateLoad(0.0, true);
    fetchLyricsForCurrent();

    if (m_autoplayRadio && m_api) {
        m_prefetchedForId = sid;
        requestRadioBatch(sid, QStringLiteral("search"), false, false);
    }
}

void MusicController::playSong(const QVariantMap& song, const QVariantList& contextQueue, int startIndex, double startSec) {
    const QVariantMap norm = normalizeSong(song, m_api);
    const QString sid = norm.value(QStringLiteral("id")).toString();
    if (sid.isEmpty()) return;

    QVariantList nextQueue;
    int resolvedIdx = 0;
    if (!contextQueue.isEmpty()) {
        nextQueue.reserve(contextQueue.size());
        for (int i = 0; i < contextQueue.size(); ++i) {
            const QVariantMap item = normalizeSong(contextQueue.at(i).toMap(), m_api);
            if (!item.value(QStringLiteral("id")).toString().isEmpty()) {
                if (item.value(QStringLiteral("id")).toString() == sid && (startIndex < 0 || startIndex == i)) {
                    resolvedIdx = nextQueue.size();
                }
                nextQueue.append(item);
            }
        }
        if (startIndex >= 0 && startIndex < nextQueue.size()) {
            resolvedIdx = startIndex;
        }
    } else {
        nextQueue.append(norm);
        resolvedIdx = 0;
    }

    m_queue = nextQueue;
    m_queueIndex = resolvedIdx;
    m_currentTrack = m_queue.value(m_queueIndex, norm).toMap();
    m_hasSavedResume = false;
    m_miniDismissed = false;
    m_restoredPosSec = qMax(0.0, startSec);
    m_radioSeeded = (m_queue.size() <= 1);
    m_radioMode = QStringLiteral("radio");
    m_prefetchedForId.clear();
    m_prebufferedNextKey.clear();
    m_engagedSongId.clear();
    m_consecutiveEarlySkips = 0;
    if (m_queue.size() > 1) {
        const QString alb = norm.value(QStringLiteral("album_name")).toString();
        m_playContextLabel = alb.isEmpty() ? QStringLiteral("Up Next Queue") : QStringLiteral("Playing \u2022 ") + alb;
    } else {
        m_playContextLabel = QStringLiteral("Taste Radio \u2022 ") + norm.value(QStringLiteral("name")).toString();
    }

    emit uiStateChanged();
    emit queueChanged();
    emit playbackStateChanged();
    startTrackCandidateLoad(m_restoredPosSec, true);
    fetchLyricsForCurrent();

    // Auto-seed Up Next radio queue if playing a standalone song or near queue end
    if (m_autoplayRadio && m_api && (m_queue.size() - 1 - m_queueIndex) <= 1) {
        m_prefetchedForId = sid;
        requestRadioBatch(sid, QStringLiteral("radio"), false, false);
    }
}

void MusicController::playSongById(const QString& songId, double startSec, const QString& contextLabel) {
    const QString sid = songId.trimmed();
    if (!m_api || sid.isEmpty()) return;
    const QString expectedUser = m_sessionUser;
    const int expectedPid = m_sessionProfileId;
    m_api->requestMusicJson("GET", QStringLiteral("/api/music/songs/") + QString::fromUtf8(QUrl::toPercentEncoding(sid)),
                            QJsonValue(), nullptr, [this, startSec, contextLabel, expectedUser, expectedPid](const QVariant& data, const QString& err) {
        if (m_sessionUser != expectedUser || m_sessionProfileId != expectedPid) return;
        if (!err.isEmpty()) {
            emit toastRequested(err);
            return;
        }
        const QVariantMap song = data.toMap();
        if (song.isEmpty()) {
            emit toastRequested(QStringLiteral("Track unavailable"));
            return;
        }
        playSong(song, QVariantList(), 0, startSec);
        if (!contextLabel.isEmpty()) {
            m_playContextLabel = contextLabel;
            emit queueChanged();
        }
    }, this);
}

void MusicController::playQueueIndex(int index) {
    if (index < 0 || index >= m_queue.size()) return;
    m_queueIndex = index;
    m_currentTrack = m_queue.at(index).toMap();
    m_hasSavedResume = false;
    m_miniDismissed = false;
    m_restoredPosSec = 0.0;
    m_prebufferedNextKey.clear();
    m_engagedSongId.clear();
    emit uiStateChanged();
    emit queueChanged();
    emit playbackStateChanged();
    startTrackCandidateLoad(0.0, true);
    fetchLyricsForCurrent();
    if (m_autoplayRadio && m_api && (m_queue.size() - 1 - m_queueIndex) <= 2 && m_prefetchedForId != currentSongId()) {
        m_prefetchedForId = currentSongId();
        requestRadioBatch(currentSongId(), m_radioMode, false, false);
    }
}

void MusicController::togglePlayPause() {
    if (!hasTrack()) return;
    if (!m_audioLoadedForCurrent) {
        m_hasSavedResume = false;
        emit playbackStateChanged();
        startTrackCandidateLoad(m_restoredPosSec, true);
        fetchLyricsForCurrent();
        return;
    }
    const bool willPlay = m_player->paused();
    if (willPlay) {
        emit musicPlaybackStarted();
    }
    m_player->setPaused(!willPlay);
}

void MusicController::stopAndDismiss() {
    if (m_audioLoadedForCurrent && playing()) {
        flushResumeSave(true);
    }
    m_player->stop();
    m_audioLoadedForCurrent = false;
    m_expandedStage = false;
    m_miniDismissed = true;
    emit uiStateChanged();
    emit playbackStateChanged();
}

void MusicController::seekAbsolute(double sec) {
    if (!hasTrack()) return;
    const double d = duration();
    const double clamped = (d > 0.5) ? qBound(0.0, sec, d) : qMax(0.0, sec);
    m_restoredPosSec = clamped;
    if (m_audioLoadedForCurrent) {
        m_player->seekAbsolute(clamped);
    } else {
        emit progressChanged();
    }
}

void MusicController::seekRelative(double deltaSec) {
    seekAbsolute(position() + deltaSec);
}

void MusicController::nextTrack(bool autoAdvance) {
    if (m_queue.isEmpty()) return;
    const double dur = duration();
    const double pos = position();
    const bool isEarlySkip = !autoAdvance && m_engagedSongId != currentSongId() && pos < qMin(30.0, dur > 5.0 ? dur * 0.4 : 30.0);
    if (isEarlySkip && !currentSongId().isEmpty()) {
        m_sessionSkippedIds.insert(currentSongId());
        ++m_consecutiveEarlySkips;
        recordServerEvent(QStringLiteral("skip"), m_currentTrack, static_cast<int>(pos));
    } else if (!autoAdvance) {
        m_consecutiveEarlySkips = 0;
    }
    if (m_shuffle && m_queue.size() > 1) {
        int pick = m_queueIndex;
        for (int tries = 0; tries < 5 && pick == m_queueIndex; ++tries) {
            pick = QRandomGenerator::global()->bounded(m_queue.size());
        }
        playQueueIndex(pick);
        return;
    }
    if (m_queueIndex + 1 < m_queue.size()) {
        const bool retuneTail = isEarlySkip && m_radioSeeded && m_autoplayRadio && m_consecutiveEarlySkips >= 2;
        playQueueIndex(m_queueIndex + 1);
        if (retuneTail && m_api && !currentSongId().isEmpty()) {
            m_consecutiveEarlySkips = 0;
            emit toastRequested(QStringLiteral("Retuning Up Next to your taste..."));
            requestRadioBatch(currentSongId(), m_radioMode, false, true);
        }
        return;
    }
    if (m_repeatMode == QStringLiteral("all")) {
        playQueueIndex(0);
        return;
    }
    if (m_autoplayRadio && m_api && !currentSongId().isEmpty()) {
        requestRadioBatch(currentSongId(), m_radioMode, true, false);
    }
}

void MusicController::previousTrack() {
    if (position() > 4.0) {
        seekAbsolute(0.0);
        return;
    }
    if (m_queueIndex > 0) {
        playQueueIndex(m_queueIndex - 1);
    } else if (!m_queue.isEmpty() && m_repeatMode == QStringLiteral("all")) {
        playQueueIndex(m_queue.size() - 1);
    } else {
        seekAbsolute(0.0);
    }
}

void MusicController::addToQueue(const QVariantMap& song, bool playNext) {
    const QVariantMap norm = normalizeSong(song, m_api);
    if (norm.value(QStringLiteral("id")).toString().isEmpty()) return;
    if (!hasTrack() || m_queue.isEmpty()) {
        playSong(norm);
        return;
    }
    const int insertAt = playNext ? qBound(0, m_queueIndex + 1, m_queue.size()) : m_queue.size();
    m_queue.insert(insertAt, norm);
    emit queueChanged();
    scheduleResumeSave(true);
    emit toastRequested(playNext ? QStringLiteral("Playing \"%1\" next").arg(norm.value(QStringLiteral("name")).toString())
                                 : QStringLiteral("Added \"%1\" to queue").arg(norm.value(QStringLiteral("name")).toString()));
}

void MusicController::removeFromQueue(int index) {
    if (index < 0 || index >= m_queue.size()) return;
    if (index == m_queueIndex && m_queue.size() == 1) {
        clearQueue();
        return;
    }
    m_queue.removeAt(index);
    if (index < m_queueIndex) {
        --m_queueIndex;
    } else if (index == m_queueIndex) {
        if (m_queueIndex >= m_queue.size()) m_queueIndex = m_queue.size() - 1;
        playQueueIndex(m_queueIndex);
        return;
    }
    emit queueChanged();
    scheduleResumeSave(true);
}

void MusicController::moveQueueItem(int fromIndex, int toIndex) {
    if (fromIndex < 0 || fromIndex >= m_queue.size() || toIndex < 0 || toIndex >= m_queue.size() || fromIndex == toIndex) {
        return;
    }
    const QVariant moved = m_queue.takeAt(fromIndex);
    m_queue.insert(toIndex, moved);
    if (m_queueIndex == fromIndex) {
        m_queueIndex = toIndex;
    } else if (fromIndex < m_queueIndex && toIndex >= m_queueIndex) {
        --m_queueIndex;
    } else if (fromIndex > m_queueIndex && toIndex <= m_queueIndex) {
        ++m_queueIndex;
    }
    emit queueChanged();
    scheduleResumeSave(true);
}

void MusicController::clearQueue() {
    m_player->stop();
    m_audioLoadedForCurrent = false;
    m_queue.clear();
    m_queueIndex = -1;
    m_currentTrack.clear();
    m_expandedStage = false;
    m_restoredPosSec = 0.0;
    m_hasSavedResume = false;
    emit queueChanged();
    emit playbackStateChanged();
    emit progressChanged();
    emit uiStateChanged();
    scheduleResumeSave(false);
}

void MusicController::saveQueueAsPlaylist(const QString& name) {
    const QString trimmed = name.trimmed();
    if (trimmed.isEmpty() || m_queue.isEmpty() || !m_api) return;
    QJsonObject body;
    body.insert(QStringLiteral("name"), trimmed);
    body.insert(QStringLiteral("description"), QStringLiteral("Saved from Aurora Music Queue"));
    const QString expectedUser = m_sessionUser;
    const int expectedPid = m_sessionProfileId;
    m_api->requestMusicJson("POST", QStringLiteral("/api/music/library/playlists"), body, nullptr,
                            [this, songs = m_queue, trimmed, expectedUser, expectedPid](const QVariant& data, const QString& err) {
        if (m_sessionUser != expectedUser || m_sessionProfileId != expectedPid) return;
        if (!err.isEmpty()) {
            emit toastRequested(err);
            return;
        }
        const qint64 pid = data.toMap().value(QStringLiteral("id")).toLongLong();
        if (pid <= 0) return;
        for (const QVariant& sv : songs) {
            const QVariantMap s = sv.toMap();
            QJsonObject sBody;
            sBody.insert(QStringLiteral("song_id"), s.value(QStringLiteral("id")).toString());
            sBody.insert(QStringLiteral("song"), QJsonObject::fromVariantMap(stripToServerSong(s)));
            m_api->requestMusicJson("POST", QStringLiteral("/api/music/library/playlists/%1/songs").arg(pid),
                                    sBody, nullptr, nullptr, this);
        }
        emit toastRequested(QStringLiteral("Saved queue as \"%1\"").arg(trimmed));
        loadLibrary();
    }, this);
}

void MusicController::startRadioFromSong(const QVariantMap& song) {
    const QVariantMap norm = normalizeSong(song, m_api.data());
    const QString sid = norm.value(QStringLiteral("id")).toString();
    if (sid.isEmpty() || !m_api) return;
    emit toastRequested(QStringLiteral("Starting radio from \"%1\"...").arg(norm.value(QStringLiteral("name")).toString()));
    const QString expectedUser = m_sessionUser;
    const int expectedPid = m_sessionProfileId;
    m_api->requestMusicJson("GET", QStringLiteral("/api/music/radio/next?song_id=%1&limit=15").arg(QString::fromUtf8(QUrl::toPercentEncoding(sid))),
                            QJsonValue(), nullptr, [this, norm, expectedUser, expectedPid](const QVariant& data, const QString& err) {
        if (m_sessionUser != expectedUser || m_sessionProfileId != expectedPid) return;
        if (!err.isEmpty()) {
            playSong(norm);
            return;
        }
        QVariantList q;
        q.append(norm);
        for (const QVariant& v : data.toList()) {
            const QVariantMap s = normalizeSong(v.toMap(), m_api.data());
            if (s.value(QStringLiteral("id")).toString() != norm.value(QStringLiteral("id")).toString()) {
                q.append(s);
            }
        }
        playSong(norm, q, 0, 0.0);
    }, this);
}

void MusicController::toggleLike(const QVariantMap& song) {
    if (!m_api) return;
    const QVariantMap target = song.isEmpty() ? m_currentTrack : normalizeSong(song, m_api.data());
    const QString sid = target.value(QStringLiteral("id")).toString();
    if (sid.isEmpty()) return;

    const bool nextLiked = !m_likedIds.contains(sid);
    QJsonObject body;
    body.insert(QStringLiteral("song_id"), sid);
    body.insert(QStringLiteral("liked"), nextLiked);
    body.insert(QStringLiteral("song"), QJsonObject::fromVariantMap(stripToServerSong(target)));

    const QString expectedUser = m_sessionUser;
    const int expectedPid = m_sessionProfileId;
    m_api->requestMusicJson("POST", QStringLiteral("/api/music/library/likes"), body, nullptr,
                            [this, sid, expectedUser, expectedPid](const QVariant& data, const QString& err) {
        if (m_sessionUser != expectedUser || m_sessionProfileId != expectedPid) return;
        if (!err.isEmpty()) {
            emit toastRequested(err);
            return;
        }
        const bool liked = data.toMap().value(QStringLiteral("liked")).toBool();
        if (liked) m_likedIds.insert(sid);
        else m_likedIds.remove(sid);
        refreshLikedFlagsOnModels();
        emit playbackStateChanged();
        emit toastRequested(liked ? QStringLiteral("Saved to Liked Songs") : QStringLiteral("Removed from Liked Songs"));
        loadLibrary();
    }, this);
}

void MusicController::toggleFollowArtist(const QString& artistId, const QString& artistName, const QString& imageUrl) {
    if (!m_api || artistId.trimmed().isEmpty()) return;
    bool currentlyFollowing = false;
    for (const QVariant& v : m_following) {
        if (v.toMap().value(QStringLiteral("artist_id")).toString() == artistId) {
            currentlyFollowing = true;
            break;
        }
    }
    const QString expectedUser = m_sessionUser;
    const int expectedPid = m_sessionProfileId;
    if (currentlyFollowing) {
        m_api->requestMusicJson("DELETE", QStringLiteral("/api/music/library/following/") + QString::fromUtf8(QUrl::toPercentEncoding(artistId)),
                                QJsonValue(), nullptr, [this, artistId, expectedUser, expectedPid](const QVariant&, const QString& err) {
            if (m_sessionUser != expectedUser || m_sessionProfileId != expectedPid) return;
            if (!err.isEmpty()) { emit toastRequested(err); return; }
            if (m_detailType == QStringLiteral("artist") && m_detailData.value(QStringLiteral("id")).toString() == artistId) {
                m_detailData.insert(QStringLiteral("is_following"), false);
                emit detailChanged();
            }
            emit toastRequested(QStringLiteral("Unfollowed artist"));
            loadLibrary();
        }, this);
    } else {
        QJsonObject body;
        body.insert(QStringLiteral("artist_id"), artistId);
        body.insert(QStringLiteral("artist_name"), artistName);
        body.insert(QStringLiteral("image_url"), imageUrl);
        m_api->requestMusicJson("POST", QStringLiteral("/api/music/library/following"), body, nullptr,
                                [this, artistId, expectedUser, expectedPid](const QVariant&, const QString& err) {
            if (m_sessionUser != expectedUser || m_sessionProfileId != expectedPid) return;
            if (!err.isEmpty()) { emit toastRequested(err); return; }
            if (m_detailType == QStringLiteral("artist") && m_detailData.value(QStringLiteral("id")).toString() == artistId) {
                m_detailData.insert(QStringLiteral("is_following"), true);
                emit detailChanged();
            }
            emit toastRequested(QStringLiteral("Following artist"));
            loadLibrary();
        }, this);
    }
}

void MusicController::blockEntity(const QString& entityType, const QString& entityId, const QString& label) {
    if (!m_api || entityId.trimmed().isEmpty()) return;
    QJsonObject body;
    body.insert(QStringLiteral("entity_type"), entityType);
    body.insert(QStringLiteral("entity_id"), entityId);
    body.insert(QStringLiteral("label"), label);
    const QString expectedUser = m_sessionUser;
    const int expectedPid = m_sessionProfileId;
    m_api->requestMusicJson("POST", QStringLiteral("/api/music/library/blocked"), body, nullptr,
                            [this, entityType, entityId, label, expectedUser, expectedPid](const QVariant&, const QString& err) {
        if (m_sessionUser != expectedUser || m_sessionProfileId != expectedPid) return;
        if (!err.isEmpty()) { emit toastRequested(err); return; }
        emit toastRequested(QStringLiteral("Muted \"%1\" from Radio & Mixes").arg(label));
        if (entityType == QStringLiteral("song") && currentSongId() == entityId) {
            nextTrack(false);
        }
        loadLibrary();
    }, this);
}

void MusicController::unblockEntity(const QString& entityType, const QString& entityId) {
    if (!m_api) return;
    const QString path = QStringLiteral("/api/music/library/blocked?entity_type=%1&entity_id=%2")
                             .arg(QString::fromUtf8(QUrl::toPercentEncoding(entityType)),
                                  QString::fromUtf8(QUrl::toPercentEncoding(entityId)));
    const QString expectedUser = m_sessionUser;
    const int expectedPid = m_sessionProfileId;
    m_api->requestMusicJson("DELETE", path, QJsonValue(), nullptr, [this, expectedUser, expectedPid](const QVariant&, const QString& err) {
        if (m_sessionUser != expectedUser || m_sessionProfileId != expectedPid) return;
        if (err.isEmpty()) {
            emit toastRequested(QStringLiteral("Unmuted item"));
            loadLibrary();
        }
    }, this);
}

void MusicController::createPlaylist(const QString& name, const QString& description) {
    if (!m_api || name.trimmed().isEmpty()) return;
    QJsonObject body;
    body.insert(QStringLiteral("name"), name.trimmed());
    body.insert(QStringLiteral("description"), description.trimmed());
    const QString expectedUser = m_sessionUser;
    const int expectedPid = m_sessionProfileId;
    m_api->requestMusicJson("POST", QStringLiteral("/api/music/library/playlists"), body, nullptr,
                            [this, n = name.trimmed(), expectedUser, expectedPid](const QVariant&, const QString& err) {
        if (m_sessionUser != expectedUser || m_sessionProfileId != expectedPid) return;
        if (!err.isEmpty()) { emit toastRequested(err); return; }
        emit toastRequested(QStringLiteral("Created playlist \"%1\"").arg(n));
        loadLibrary();
    }, this);
}

void MusicController::renamePlaylist(qint64 playlistId, const QString& name, const QString& description) {
    if (!m_api || playlistId <= 0 || name.trimmed().isEmpty()) return;
    QJsonObject body;
    body.insert(QStringLiteral("name"), name.trimmed());
    body.insert(QStringLiteral("description"), description.trimmed());
    const QString expectedUser = m_sessionUser;
    const int expectedPid = m_sessionProfileId;
    m_api->requestMusicJson("PUT", QStringLiteral("/api/music/library/playlists/%1").arg(playlistId), body, nullptr,
                            [this, playlistId, expectedUser, expectedPid](const QVariant&, const QString& err) {
        if (m_sessionUser != expectedUser || m_sessionProfileId != expectedPid) return;
        if (!err.isEmpty()) { emit toastRequested(err); return; }
        emit toastRequested(QStringLiteral("Playlist updated"));
        loadLibrary();
        if (m_detailType == QStringLiteral("user_playlist") && m_detailData.value(QStringLiteral("id")).toLongLong() == playlistId) {
            openUserPlaylist(playlistId);
        }
    }, this);
}

void MusicController::deletePlaylist(qint64 playlistId) {
    if (!m_api || playlistId <= 0) return;
    const QString expectedUser = m_sessionUser;
    const int expectedPid = m_sessionProfileId;
    m_api->requestMusicJson("DELETE", QStringLiteral("/api/music/library/playlists/%1").arg(playlistId), QJsonValue(), nullptr,
                            [this, playlistId, expectedUser, expectedPid](const QVariant&, const QString& err) {
        if (m_sessionUser != expectedUser || m_sessionProfileId != expectedPid) return;
        if (!err.isEmpty()) { emit toastRequested(err); return; }
        if (m_detailType == QStringLiteral("user_playlist") && m_detailData.value(QStringLiteral("id")).toLongLong() == playlistId) {
            clearDetail();
        }
        emit toastRequested(QStringLiteral("Deleted playlist"));
        loadLibrary();
    }, this);
}

void MusicController::addSongToPlaylist(qint64 playlistId, const QVariantMap& song) {
    if (!m_api || playlistId <= 0) return;
    const QVariantMap target = song.isEmpty() ? m_currentTrack : normalizeSong(song, m_api.data());
    const QString sid = target.value(QStringLiteral("id")).toString();
    if (sid.isEmpty()) return;
    QJsonObject body;
    body.insert(QStringLiteral("song_id"), sid);
    body.insert(QStringLiteral("song"), QJsonObject::fromVariantMap(stripToServerSong(target)));
    const QString expectedUser = m_sessionUser;
    const int expectedPid = m_sessionProfileId;
    m_api->requestMusicJson("POST", QStringLiteral("/api/music/library/playlists/%1/songs").arg(playlistId), body, nullptr,
                            [this, playlistId, expectedUser, expectedPid](const QVariant&, const QString& err) {
        if (m_sessionUser != expectedUser || m_sessionProfileId != expectedPid) return;
        if (!err.isEmpty()) { emit toastRequested(err); return; }
        emit toastRequested(QStringLiteral("Added song to playlist"));
        loadLibrary();
        if (m_detailType == QStringLiteral("user_playlist") && m_detailData.value(QStringLiteral("id")).toLongLong() == playlistId) {
            openUserPlaylist(playlistId);
        }
    }, this);
}

void MusicController::removeSongFromPlaylist(qint64 playlistId, const QString& songId) {
    if (!m_api || playlistId <= 0 || songId.trimmed().isEmpty()) return;
    const QString path = QStringLiteral("/api/music/library/playlists/%1/songs/%2")
                             .arg(playlistId)
                             .arg(QString::fromUtf8(QUrl::toPercentEncoding(songId)));
    const QString expectedUser = m_sessionUser;
    const int expectedPid = m_sessionProfileId;
    m_api->requestMusicJson("DELETE", path, QJsonValue(), nullptr, [this, playlistId, expectedUser, expectedPid](const QVariant&, const QString& err) {
        if (m_sessionUser != expectedUser || m_sessionProfileId != expectedPid) return;
        if (!err.isEmpty()) { emit toastRequested(err); return; }
        emit toastRequested(QStringLiteral("Removed from playlist"));
        loadLibrary();
        if (m_detailType == QStringLiteral("user_playlist") && m_detailData.value(QStringLiteral("id")).toLongLong() == playlistId) {
            openUserPlaylist(playlistId);
        }
    }, this);
}

void MusicController::setVolume(double vol) {
    const double clamped = qBound(0.0, vol, 150.0);
    if (clamped > 0.5) {
        m_preMuteVolume = clamped;
    }
    if (!qFuzzyCompare(m_volume, clamped)) {
        m_volume = clamped;
        m_player->setVolume(clamped);
        savePrefs();
        emit settingsChanged();
    }
}

void MusicController::toggleMute() {
    if (m_volume > 0.5) {
        m_preMuteVolume = m_volume;
        setVolume(0.0);
        emit toastRequested(QStringLiteral("Music muted"));
    } else {
        setVolume(m_preMuteVolume > 0.5 ? m_preMuteVolume : 85.0);
        emit toastRequested(QStringLiteral("Music unmuted"));
    }
}

void MusicController::setSpeed(double rate) {
    const double clamped = qBound(0.5, rate, 2.0);
    if (!qFuzzyCompare(m_speed, clamped)) {
        m_speed = clamped;
        m_player->setSpeed(clamped);
        savePrefs();
        emit settingsChanged();
    }
}

void MusicController::setBitrate(const QString& bitrate) {
    const QString norm = bitrate.trimmed().isEmpty() ? QStringLiteral("320kbps") : bitrate.trimmed();
    if (m_bitrate != norm) {
        m_bitrate = norm;
        savePrefs();
        emit settingsChanged();
        if (m_audioLoadedForCurrent && hasTrack()) {
            const double pos = position();
            startTrackCandidateLoad(pos, false);
        }
    }
}

void MusicController::setPreferProxy(bool prefer) {
    if (m_preferProxy != prefer) {
        m_preferProxy = prefer;
        savePrefs();
        emit settingsChanged();
        if (m_audioLoadedForCurrent && hasTrack()) {
            startTrackCandidateLoad(position(), false);
        }
    }
}

void MusicController::setAutoplayRadio(bool enabled) {
    if (m_autoplayRadio != enabled) {
        m_autoplayRadio = enabled;
        savePrefs();
        emit settingsChanged();
    }
}

void MusicController::setShuffle(bool enabled) {
    if (m_shuffle != enabled) {
        m_shuffle = enabled;
        emit queueChanged();
    }
}

void MusicController::cycleRepeatMode() {
    if (m_repeatMode == QStringLiteral("off")) setRepeatMode(QStringLiteral("all"));
    else if (m_repeatMode == QStringLiteral("all")) setRepeatMode(QStringLiteral("one"));
    else setRepeatMode(QStringLiteral("off"));
}

void MusicController::setRepeatMode(const QString& mode) {
    QString norm = mode.trimmed().toLower();
    if (norm != QStringLiteral("all") && norm != QStringLiteral("one")) norm = QStringLiteral("off");
    if (m_repeatMode != norm) {
        m_repeatMode = norm;
        emit queueChanged();
    }
}

void MusicController::setEqEnabled(bool enabled) {
    if (m_eqEnabled != enabled) {
        m_eqEnabled = enabled;
        m_player->setEqualizer(m_eqEnabled, m_eqBands, deepBassActive());
        savePrefs();
        emit eqChanged();
    }
}

void MusicController::toggleDeepBass() {
    if (deepBassActive()) {
        if (m_hasSavedEqSnapshot && m_prevEqPreset != QStringLiteral("Aurora Deep Bass")) {
            m_eqEnabled = m_prevEqEnabled;
            m_eqPreset = m_prevEqPreset;
            m_eqBands = m_prevEqBands;
        } else {
            m_eqEnabled = false;
            m_eqPreset = QStringLiteral("Flat");
            m_eqBands = presetGains(QStringLiteral("Flat"));
        }
        m_hasSavedEqSnapshot = false;
        m_player->setEqualizer(m_eqEnabled, m_eqBands, false);
        savePrefs();
        emit eqChanged();
        emit toastRequested(QStringLiteral("Aurora Deep Bass disabled"));
        return;
    }

    if (m_eqPreset != QStringLiteral("Aurora Deep Bass")) {
        m_prevEqEnabled = m_eqEnabled;
        m_prevEqPreset = m_eqPreset;
        m_prevEqBands = m_eqBands;
        m_hasSavedEqSnapshot = true;
    }
    m_eqEnabled = true;
    m_eqPreset = QStringLiteral("Aurora Deep Bass");
    m_eqBands = presetGains(QStringLiteral("Aurora Deep Bass"));
    m_player->setEqualizer(true, m_eqBands, true);
    savePrefs();
    emit eqChanged();
    emit toastRequested(QStringLiteral("Aurora Deep Bass enabled"));
}

void MusicController::applyEqPreset(const QString& presetName) {
    m_eqPreset = presetName;
    m_eqBands = presetGains(presetName);
    m_hasSavedEqSnapshot = false;
    m_player->setEqualizer(m_eqEnabled, m_eqBands, deepBassActive());
    savePrefs();
    emit eqChanged();
}

void MusicController::setEqBandGain(int index, double gainDb) {
    if (index < 0 || index >= m_eqBands.size()) return;
    m_eqBands[index] = qBound(-12.0, gainDb, 12.0);
    m_eqPreset = QStringLiteral("Custom");
    m_hasSavedEqSnapshot = false;
    m_player->setEqualizer(m_eqEnabled, m_eqBands, false);
    savePrefs();
    emit eqChanged();
}

void MusicController::setSleepTimer(const QString& mode) {
    m_sleepTimerMode = mode.trimmed().isEmpty() ? QStringLiteral("off") : mode.trimmed();
    if (m_sleepTimerMode == QStringLiteral("5m")) m_sleepRemainingSec = 5 * 60;
    else if (m_sleepTimerMode == QStringLiteral("15m")) m_sleepRemainingSec = 15 * 60;
    else if (m_sleepTimerMode == QStringLiteral("30m")) m_sleepRemainingSec = 30 * 60;
    else if (m_sleepTimerMode == QStringLiteral("45m")) m_sleepRemainingSec = 45 * 60;
    else if (m_sleepTimerMode == QStringLiteral("60m")) m_sleepRemainingSec = 60 * 60;
    else m_sleepRemainingSec = 0;

    if (m_sleepRemainingSec > 0) m_sleepCountdown.start();
    else m_sleepCountdown.stop();
    emit settingsChanged();
}

bool MusicController::isSongDownloaded(const QString& songId) const {
    if (songId.isEmpty() || !m_offlineIndex.contains(songId)) return false;
    return QFile::exists(m_offlineIndex.value(songId).toMap().value(QStringLiteral("local_path")).toString());
}

bool MusicController::isSongDownloading(const QString& songId) const {
    return m_activeDownloadIds.contains(songId);
}

void MusicController::downloadSongOffline(const QVariantMap& song) {
    if (!m_api) return;
    const QVariantMap norm = normalizeSong(song, m_api);
    const QString sid = norm.value(QStringLiteral("id")).toString();
    if (sid.isEmpty() || isSongDownloaded(sid) || m_activeDownloadIds.contains(sid)) return;

    const QString dir = offlineMusicDir();
    if (dir.isEmpty()) return;
    QDir().mkpath(dir);

    const QStringList urls = buildCandidateUrls(norm);
    QString downloadUrl;
    for (const QString& u : urls) {
        if (u.startsWith(QStringLiteral("http"), Qt::CaseInsensitive)) {
            downloadUrl = u;
            break;
        }
    }
    if (downloadUrl.isEmpty()) {
        emit toastRequested(QStringLiteral("No downloadable audio stream URL found"));
        return;
    }

    const QString safeName = DownloadManager::sanitizeFileName(
        QStringLiteral("%1 - %2").arg(norm.value(QStringLiteral("name")).toString(), sid));
    const QString finalPath = QDir(dir).filePath(safeName + QStringLiteral(".m4a"));
    const QString tmpPath = finalPath + QStringLiteral(".tmp");

    m_activeDownloadIds.insert(sid);
    emit offlineChanged();
    emit toastRequested(QStringLiteral("Downloading \"%1\" for offline listening...").arg(norm.value(QStringLiteral("name")).toString()));

    QNetworkReply* reply = m_api->getMusicFile(downloadUrl);
    connect(reply, &QNetworkReply::finished, this, [this, reply, sid, norm, finalPath, tmpPath]() {
        m_activeDownloadIds.remove(sid);
        const QByteArray data = (reply->isOpen() && reply->isReadable()) ? reply->readAll() : QByteArray();
        const int status = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
        const bool ok = (reply->error() == QNetworkReply::NoError) && status >= 200 && status < 300 && data.size() > 4096;
        reply->deleteLater();
        if (!ok) {
            emit offlineChanged();
            emit toastRequested(QStringLiteral("Offline music download failed"));
            return;
        }
        QFile f(tmpPath);
        if (!f.open(QIODevice::WriteOnly | QIODevice::Truncate) || f.write(data) != data.size()) {
            f.close();
            QFile::remove(tmpPath);
            emit offlineChanged();
            emit toastRequested(QStringLiteral("Failed saving offline audio file"));
            return;
        }
        f.close();
        QFile::remove(finalPath);
        if (!QFile::rename(tmpPath, finalPath)) {
            QFile::remove(tmpPath);
            emit offlineChanged();
            return;
        }
        QVariantMap meta = norm;
        meta.insert(QStringLiteral("local_path"), finalPath);
        meta.insert(QStringLiteral("downloaded_at"), QDateTime::currentMSecsSinceEpoch());
        meta.insert(QStringLiteral("offline_downloaded"), true);
        m_offlineIndex.insert(sid, meta);
        saveOfflineIndex();
        if (currentSongId() == sid) {
            m_currentTrack.insert(QStringLiteral("offline_downloaded"), true);
            emit playbackStateChanged();
        }
        emit offlineChanged();
        emit toastRequested(QStringLiteral("Saved \"%1\" offline").arg(norm.value(QStringLiteral("name")).toString()));
    });
}

void MusicController::removeOfflineSong(const QString& songId) {
    if (!m_offlineIndex.contains(songId)) return;
    const QString path = m_offlineIndex.value(songId).toMap().value(QStringLiteral("local_path")).toString();
    if (!path.isEmpty()) QFile::remove(path);
    m_offlineIndex.remove(songId);
    saveOfflineIndex();
    if (currentSongId() == songId) {
        m_currentTrack.insert(QStringLiteral("offline_downloaded"), false);
        emit playbackStateChanged();
    }
    emit offlineChanged();
    emit toastRequested(QStringLiteral("Removed offline track"));
}

void MusicController::fetchLyricsForCurrent(bool force) {
    const QString sid = currentSongId();
    if (!m_api || sid.isEmpty()) return;
    if (!force && m_lyricsSongId == sid && (!m_lyricsLines.isEmpty() || !m_lyricsPlain.isEmpty())) {
        return;
    }
    m_lyricsSongId = sid;
    m_lyricsLoading = true;
    m_lyricsSynced = false;
    m_lyricsLines.clear();
    m_lyricsPlain.clear();
    m_lyricsSource.clear();
    emit lyricsChanged();

    m_api->requestMusicJson("GET", QStringLiteral("/api/music/songs/%1/lyrics").arg(QString::fromUtf8(QUrl::toPercentEncoding(sid))),
                            QJsonValue(), &m_lyricsSeq, [this, sid](const QVariant& data, const QString& err) {
        if (currentSongId() != sid) return;
        m_lyricsLoading = false;
        if (!err.isEmpty()) {
            emit lyricsChanged();
            return;
        }
        const QVariantMap res = data.toMap();
        QVariantList lines = res.value(QStringLiteral("lines")).toList();
        const QString lrcText = res.value(QStringLiteral("lrc_text")).toString();
        if (lines.isEmpty() && !lrcText.isEmpty()) {
            lines = parseSyncedLyrics(lrcText);
        }
        m_lyricsSynced = !lines.isEmpty();
        m_lyricsLines = lines;
        m_lyricsPlain = res.value(QStringLiteral("plain_lyrics")).toString();
        m_lyricsSource = res.value(QStringLiteral("provider")).toString();
        emit lyricsChanged();
    }, this);
}

QString MusicController::formatDuration(double seconds) const {
    if (seconds <= 0.0) return QStringLiteral("0:00");
    const qint64 tot = static_cast<qint64>(seconds);
    return QStringLiteral("%1:%2").arg(tot / 60).arg(tot % 60, 2, 10, QChar('0'));
}

QStringList MusicController::buildCandidateUrls(const QVariantMap& song) const {
    QStringList urls;
    const QString sid = song.value(QStringLiteral("id")).toString();
    if (!sid.isEmpty() && m_offlineIndex.contains(sid)) {
        const QString localPath = m_offlineIndex.value(sid).toMap().value(QStringLiteral("local_path")).toString();
        if (!localPath.isEmpty() && QFile::exists(localPath)) {
            urls << localPath;
        }
    }

    const QVariantMap brMap = song.value(QStringLiteral("bitrate_urls")).toMap();
    QStringList cdnPriority;
    if (m_bitrate == QStringLiteral("96kbps")) {
        cdnPriority << brMap.value(QStringLiteral("96kbps")).toString()
                    << brMap.value(QStringLiteral("160kbps")).toString()
                    << brMap.value(QStringLiteral("320kbps")).toString();
    } else if (m_bitrate == QStringLiteral("160kbps")) {
        cdnPriority << brMap.value(QStringLiteral("160kbps")).toString()
                    << brMap.value(QStringLiteral("320kbps")).toString()
                    << brMap.value(QStringLiteral("96kbps")).toString();
    } else {
        cdnPriority << brMap.value(QStringLiteral("320kbps")).toString()
                    << brMap.value(QStringLiteral("160kbps")).toString()
                    << brMap.value(QStringLiteral("96kbps")).toString();
    }

    QString proxyUrl = song.value(QStringLiteral("proxy_stream_url")).toString().trimmed();
    if (proxyUrl.isEmpty() && m_api && !sid.isEmpty()) {
        proxyUrl = m_api->buildMusicStreamUrl(sid, song.value(QStringLiteral("proxy_url")).toString());
    }

    if (m_preferProxy) {
        if (!proxyUrl.isEmpty()) urls << proxyUrl;
        for (const QString& u : cdnPriority) {
            if (!u.trimmed().isEmpty() && !urls.contains(u.trimmed())) urls << u.trimmed();
        }
    } else {
        for (const QString& u : cdnPriority) {
            if (!u.trimmed().isEmpty() && !urls.contains(u.trimmed())) urls << u.trimmed();
        }
        if (!proxyUrl.isEmpty() && !urls.contains(proxyUrl)) urls << proxyUrl;
    }
    return urls;
}

void MusicController::startTrackCandidateLoad(double startPosSec, bool emitStartEvent) {
    m_candidates = buildCandidateUrls(m_currentTrack);
    m_candidateIdx = 0;
    if (m_candidates.isEmpty()) {
        emit toastRequested(QStringLiteral("No audio stream URL available for this track"));
        return;
    }
    m_audioLoadedForCurrent = true;
    emit musicPlaybackStarted();
    m_player->loadAndPlay(m_candidates.first(), startPosSec, false);
    if (emitStartEvent) {
        recordServerEvent(QStringLiteral("play_start"), m_currentTrack, static_cast<int>(startPosSec));
        flushResumeSave(true);
    }
}

void MusicController::handlePlayerEnded(bool reachedEof, const QString& error) {
    if (!m_audioLoadedForCurrent || !hasTrack()) return;

    if (!reachedEof && !error.isEmpty()) {
        if (m_candidateIdx + 1 < m_candidates.size()) {
            ++m_candidateIdx;
            const double resumePos = m_player->position();
            qInfo("[Music] Audio failover to candidate %d/%lld (%s)",
                  m_candidateIdx + 1, static_cast<long long>(m_candidates.size()),
                  qPrintable(m_candidates.at(m_candidateIdx).left(64)));
            m_player->loadAndPlay(m_candidates.at(m_candidateIdx), resumePos, false);
            return;
        }
        emit toastRequested(QStringLiteral("Audio stream failed: %1").arg(error));
        return;
    }

    if (reachedEof) {
        recordServerEvent(QStringLiteral("play_complete"), m_currentTrack, static_cast<int>(duration()));
        if (m_sleepTimerMode == QStringLiteral("track")) {
            m_sleepTimerMode = QStringLiteral("off");
            m_sleepRemainingSec = 0;
            m_player->setPaused(true);
            emit settingsChanged();
            emit toastRequested(QStringLiteral("Sleep timer paused after track"));
            return;
        }
        if (m_repeatMode == QStringLiteral("one")) {
            m_player->loadAndPlay(m_candidates.at(qBound(0, m_candidateIdx, m_candidates.size() - 1)), 0.0, false);
            return;
        }
        nextTrack(true);
    }
}

void MusicController::recordServerEvent(const QString& eventType, const QVariantMap& song, int posSec) {
    const QString sid = song.value(QStringLiteral("id")).toString();
    if (!m_api || m_sessionProfileId <= 0 || sid.isEmpty()) return;
    QJsonObject body;
    body.insert(QStringLiteral("session_id"), m_sessionId);
    body.insert(QStringLiteral("song_id"), sid);
    body.insert(QStringLiteral("event_type"), eventType);
    body.insert(QStringLiteral("position_sec"), qMax(0, posSec));
    if (eventType == QStringLiteral("play_start") ||
        eventType == QStringLiteral("play_engaged") ||
        eventType == QStringLiteral("play_complete") ||
        eventType == QStringLiteral("skip")) {
        body.insert(QStringLiteral("song"), QJsonObject::fromVariantMap(stripToServerSong(song)));
    }
    m_api->requestMusicJson("POST", QStringLiteral("/api/music/events"), body, nullptr, nullptr, this);
}

void MusicController::applyRestoredSnapshot(const QVariantMap& songRaw, const QVariantList& queueRaw, int posSec, qint64 updatedEpochMs) {
    const QVariantMap norm = normalizeSong(songRaw, m_api);
    if (norm.value(QStringLiteral("id")).toString().isEmpty()) return;

    QVariantList q;
    int matchedIdx = -1;
    for (int i = 0; i < queueRaw.size(); ++i) {
        const QVariantMap item = normalizeSong(queueRaw.at(i).toMap(), m_api);
        if (!item.value(QStringLiteral("id")).toString().isEmpty()) {
            if (item.value(QStringLiteral("id")).toString() == norm.value(QStringLiteral("id")).toString()) {
                matchedIdx = q.size();
            }
            q.append(item);
        }
    }
    if (matchedIdx < 0) {
        q.prepend(norm);
        matchedIdx = 0;
    }

    m_currentTrack = q.at(matchedIdx).toMap();
    m_queue = q;
    m_queueIndex = matchedIdx;
    m_audioLoadedForCurrent = false;
    m_restoredPosSec = qMax(0, posSec);
    m_hasSavedResume = true;
    m_localUpdatedMs = updatedEpochMs;
    m_miniDismissed = false;

    emit queueChanged();
    emit playbackStateChanged();
    emit progressChanged();
    emit uiStateChanged();
    fetchLyricsForCurrent();
}

void MusicController::refreshLikedFlagsOnModels() {
    auto patchList = [this](QVariantList& list) {
        for (int i = 0; i < list.size(); ++i) {
            QVariantMap m = list.at(i).toMap();
            const QString id = m.value(QStringLiteral("id")).toString();
            if (!id.isEmpty()) {
                m.insert(QStringLiteral("is_liked"), m_likedIds.contains(id));
                list[i] = m;
            }
        }
    };
    patchList(m_queue);
    if (!m_currentTrack.isEmpty()) {
        m_currentTrack.insert(QStringLiteral("is_liked"), m_likedIds.contains(currentSongId()));
    }
    QVariantList trending = m_homeData.value(QStringLiteral("trending")).toList();
    QVariantList jump = m_homeData.value(QStringLiteral("jump_back_in")).toList();
    patchList(trending);
    patchList(jump);
    m_homeData.insert(QStringLiteral("trending"), trending);
    m_homeData.insert(QStringLiteral("jump_back_in"), jump);
    if (!m_searchResults.isEmpty()) {
        QVariantList srSongs = m_searchResults.value(QStringLiteral("songs")).toList();
        patchList(srSongs);
        m_searchResults.insert(QStringLiteral("songs"), srSongs);
        emit searchChanged();
    }
    emit homeChanged();
    emit queueChanged();
}

void MusicController::loadPrefs() {
    QFile f(prefsPath());
    if (!f.open(QIODevice::ReadOnly)) return;
    const QJsonDocument doc = QJsonDocument::fromJson(f.readAll());
    if (!doc.isObject()) return;
    const QJsonObject o = doc.object();
    m_volume = qBound(0.0, o.value(QStringLiteral("volume")).toDouble(85.0), 150.0);
    if (m_volume > 0.5) m_preMuteVolume = m_volume;
    m_speed = qBound(0.5, o.value(QStringLiteral("speed")).toDouble(1.0), 2.0);
    if (!o.value(QStringLiteral("bitrate")).toString().isEmpty()) {
        m_bitrate = o.value(QStringLiteral("bitrate")).toString();
    }
    m_preferProxy = o.value(QStringLiteral("prefer_proxy")).toBool(false);
    m_autoplayRadio = o.value(QStringLiteral("autoplay_radio")).toBool(true);
    m_eqEnabled = o.value(QStringLiteral("eq_enabled")).toBool(false);
    if (!o.value(QStringLiteral("eq_preset")).toString().isEmpty()) {
        m_eqPreset = o.value(QStringLiteral("eq_preset")).toString();
    }
    const QJsonArray bands = o.value(QStringLiteral("eq_bands")).toArray();
    if (bands.size() == 10) {
        m_eqBands.clear();
        for (const QJsonValue& v : bands) m_eqBands.append(qBound(-12.0, v.toDouble(), 12.0));
    }
}

void MusicController::savePrefs() {
    const QString path = prefsPath();
    if (path.isEmpty()) return;
    QJsonObject o;
    o.insert(QStringLiteral("volume"), m_volume);
    o.insert(QStringLiteral("speed"), m_speed);
    o.insert(QStringLiteral("bitrate"), m_bitrate);
    o.insert(QStringLiteral("prefer_proxy"), m_preferProxy);
    o.insert(QStringLiteral("autoplay_radio"), m_autoplayRadio);
    o.insert(QStringLiteral("eq_enabled"), m_eqEnabled);
    o.insert(QStringLiteral("eq_preset"), m_eqPreset);
    QJsonArray bands;
    for (double g : m_eqBands) bands.append(g);
    o.insert(QStringLiteral("eq_bands"), bands);

    QSaveFile sf(path);
    if (sf.open(QIODevice::WriteOnly)) {
        sf.write(QJsonDocument(o).toJson(QJsonDocument::Indented));
        sf.commit();
    }
}

void MusicController::loadLocalResumeState() {
    QFile f(resumeStatePath());
    if (!f.open(QIODevice::ReadOnly)) return;
    const QJsonDocument doc = QJsonDocument::fromJson(f.readAll());
    if (!doc.isObject()) return;
    const QJsonObject o = doc.object();
    const QVariantMap song = o.value(QStringLiteral("song")).toObject().toVariantMap();
    if (song.isEmpty()) return;
    applyRestoredSnapshot(song,
                          o.value(QStringLiteral("queue")).toArray().toVariantList(),
                          o.value(QStringLiteral("position_sec")).toInt(),
                          o.value(QStringLiteral("updated_at_ms")).toInteger());
}

void MusicController::scheduleResumeSave(bool syncServerNow) {
    m_pendingServerSync = m_pendingServerSync || syncServerNow;
    if (!m_resumeDebounce.isActive()) {
        m_resumeDebounce.start();
    }
}

void MusicController::flushResumeSave(bool syncServer) {
    m_resumeDebounce.stop();
    const QString path = resumeStatePath();
    if (path.isEmpty()) return;

    const int posSec = static_cast<int>(position());
    m_localUpdatedMs = QDateTime::currentMSecsSinceEpoch();

    QJsonObject o;
    o.insert(QStringLiteral("updated_at_ms"), m_localUpdatedMs);
    o.insert(QStringLiteral("position_sec"), posSec);
    if (hasTrack()) {
        o.insert(QStringLiteral("song"), QJsonObject::fromVariantMap(stripToServerSong(m_currentTrack)));
        QJsonArray qArr;
        const int maxQ = qMin(40, static_cast<int>(m_queue.size()));
        for (int i = 0; i < maxQ; ++i) {
            qArr.append(QJsonObject::fromVariantMap(stripToServerSong(m_queue.at(i).toMap())));
        }
        o.insert(QStringLiteral("queue"), qArr);
    }

    QSaveFile sf(path);
    if (sf.open(QIODevice::WriteOnly)) {
        sf.write(QJsonDocument(o).toJson(QJsonDocument::Compact));
        sf.commit();
    }

    if (syncServer && hasTrack() && m_api && m_sessionProfileId > 0) {
        QJsonObject apiBody;
        apiBody.insert(QStringLiteral("song_id"), currentSongId());
        apiBody.insert(QStringLiteral("position_sec"), posSec);
        apiBody.insert(QStringLiteral("song"), QJsonObject::fromVariantMap(stripToServerSong(m_currentTrack)));
        QJsonArray qArr;
        const int maxQ = qMin(30, static_cast<int>(m_queue.size()));
        for (int i = 0; i < maxQ; ++i) {
            qArr.append(QJsonObject::fromVariantMap(stripToServerSong(m_queue.at(i).toMap())));
        }
        apiBody.insert(QStringLiteral("queue"), qArr);
        m_api->requestMusicJson("POST", QStringLiteral("/api/music/library/now-playing"), apiBody, nullptr, nullptr, this);
    }
}

void MusicController::loadOfflineIndex() {
    QFile f(offlineIndexPath());
    if (!f.open(QIODevice::ReadOnly)) return;
    const QJsonDocument doc = QJsonDocument::fromJson(f.readAll());
    if (doc.isObject()) {
        m_offlineIndex = doc.object().toVariantMap();
    }
}

void MusicController::saveOfflineIndex() {
    const QString path = offlineIndexPath();
    if (path.isEmpty()) return;
    QDir().mkpath(QFileInfo(path).absolutePath());
    QSaveFile sf(path);
    if (sf.open(QIODevice::WriteOnly)) {
        sf.write(QJsonDocument(QJsonObject::fromVariantMap(m_offlineIndex)).toJson(QJsonDocument::Indented));
        sf.commit();
    }
}
