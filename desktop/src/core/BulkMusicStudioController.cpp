#include "core/BulkMusicStudioController.hpp"

#include "core/AppConfigStore.hpp"
#include "core/AuroraApiClient.hpp"
#include "core/MusicMp3Exporter.hpp"
#include "core/SongDeduplicator.hpp"

#include <QClipboard>
#include <QDebug>
#include <QDir>
#include <QFile>
#include <QFileInfo>
#include <QGuiApplication>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QSaveFile>
#include <QUrl>
#include <QUrlQuery>
#include <algorithm>

namespace {
constexpr int kMaxConcurrentSearches = 2;
constexpr int kMatchedThreshold = 80;
constexpr int kAutoDlThreshold = 85;
} // namespace

BulkMusicStudioController::BulkMusicStudioController(AppConfigStore* config,
                                                     AuroraApiClient* api,
                                                     MusicMp3Exporter* exporter,
                                                     QObject* parent)
    : QAbstractListModel(parent),
      m_config(config),
      m_api(api),
      m_exporter(exporter),
      m_spotify(new SpotifyClient(config, this)) {
    m_saveTimer.setSingleShot(true);
    m_saveTimer.setInterval(450);
    connect(&m_saveTimer, &QTimer::timeout, this, &BulkMusicStudioController::flushSaveState);

    m_autoClearTimer.setSingleShot(true);
    m_autoClearTimer.setInterval(1600);
    connect(&m_autoClearTimer, &QTimer::timeout, this, [this]() {
        if (m_savingPlaylist) {
            m_autoClearTimer.start();
            return;
        }
        if (m_exporter && (m_exporter->active() || m_exporter->activeCount() > 0)) {
            return;
        }
        clearCompletedRows();
    });

    if (m_exporter) {
        connect(m_exporter, &MusicMp3Exporter::jobUpdated, this,
                [this](const QString& jobId, const QString& stage, double progress,
                       const QString& outputPath, const QString& error) {
            const QString rowId = m_jobToRowId.value(jobId);
            if (!rowId.isEmpty()) {
                const int idx = indexOfRow(rowId);
                if (idx >= 0) {
                    StudioRow& r = m_rows[idx];
                    r.exportStage = stage;
                    r.exportProgress = progress;
                    r.outputPath = outputPath;
                    r.exportError = error;
                    emitRowChanged(idx);
                    emit summaryChanged();
                }
            }
            if (stage == QStringLiteral("Done")) {
                if (!m_exporter->active() && m_exporter->activeCount() == 0) {
                    m_autoClearTimer.start();
                }
            } else if (stage == QStringLiteral("Queued") || stage == QStringLiteral("Downloading") ||
                       stage == QStringLiteral("Converting") || stage == QStringLiteral("Tagging") ||
                       stage == QStringLiteral("Copying USB")) {
                m_autoClearTimer.stop();
            }
        });
        connect(m_exporter, &MusicMp3Exporter::settingsChanged, this, &BulkMusicStudioController::recomputeDuplicates);
        connect(m_exporter, &MusicMp3Exporter::drivesChanged, this, &BulkMusicStudioController::recomputeDuplicates);
    }

    connect(m_spotify, &SpotifyClient::authStateChanged, this, [this]() {
        m_spotifyLoading = false;
        emit spotifyChanged();
    });
    connect(m_spotify, &SpotifyClient::credentialsRequired, this, [this](const QString&, const QString& reason) {
        m_spotifyLoading = false;
        m_spotifyCredsNeeded = true;
        m_spotifyCredsReason = reason;
        setStatus(reason, true);
        emit spotifyChanged();
    });
    connect(m_spotify, &SpotifyClient::errorOccurred, this, [this](const QString& msg) {
        m_spotifyLoading = false;
        setStatus(msg, true);
        emit toastRequested(msg);
        emit spotifyChanged();
    });
    connect(m_spotify, &SpotifyClient::userPlaylistsFetched, this, [this](const QVariantList& lists) {
        m_spotifyLoading = false;
        m_spotifyUserPlaylists = lists;
        emit spotifyChanged();
    });
    connect(m_spotify, &SpotifyClient::playlistFetched, this,
            [this](const QString&, const QString& name, const QList<ImportedTrackRequest>& tracks, bool truncated) {
        m_spotifyLoading = false;
        if (!truncated) {
            m_spotifyCredsNeeded = false;
            m_spotifyCredsReason.clear();
        }
        const int added = appendRequests(tracks, name);
        const QString msg = truncated
                                ? QStringLiteral("Loaded first %1 Spotify tracks — add credentials below for full playlist").arg(added)
                                : QStringLiteral("Imported %1 tracks from Spotify%2")
                                      .arg(added)
                                      .arg(name.isEmpty() ? QString() : QStringLiteral(" (\"%1\")").arg(name));
        setStatus(msg, false);
        emit toastRequested(msg);
        emit spotifyChanged();
    });

    loadState();
}

BulkMusicStudioController::~BulkMusicStudioController() {
    flushSaveState();
}

int BulkMusicStudioController::rowCount(const QModelIndex& parent) const {
    if (parent.isValid()) return 0;
    return m_rows.size();
}

QVariant BulkMusicStudioController::data(const QModelIndex& index, int role) const {
    if (!index.isValid() || index.row() < 0 || index.row() >= m_rows.size()) return {};
    const StudioRow& r = m_rows.at(index.row());
    switch (role) {
    case RowIdRole: return r.rowId;
    case RawQueryRole: return r.req.rawLine;
    case ReqTitleRole: return r.req.title;
    case ReqArtistRole: return r.req.artist;
    case ReqAlbumRole: return r.req.album;
    case ReqDurationRole: return r.req.durationSec;
    case CheckedRole: return r.checked;
    case MatchStateRole: return r.matchState;
    case MatchScoreRole: return r.matchScore;
    case DuplicateReasonRole: return r.duplicateReason;
    case DuplicateOverrideRole: return r.duplicateOverride;
    case MatchedSongRole: return r.matchedSong;
    case CandidatesRole: return r.candidates;
    case ExportJobIdRole: return r.exportJobId;
    case ExportStageRole: return r.exportStage;
    case ExportProgressRole: return r.exportProgress;
    case ExportErrorRole: return r.exportError;
    case OutputPathRole: return r.outputPath;
    default: return {};
    }
}

QHash<int, QByteArray> BulkMusicStudioController::roleNames() const {
    return {
        {RowIdRole, "row_id"},
        {RawQueryRole, "raw_query"},
        {ReqTitleRole, "req_title"},
        {ReqArtistRole, "req_artist"},
        {ReqAlbumRole, "req_album"},
        {ReqDurationRole, "req_duration_sec"},
        {CheckedRole, "checked"},
        {MatchStateRole, "match_state"},
        {MatchScoreRole, "match_score"},
        {DuplicateReasonRole, "duplicate_reason"},
        {DuplicateOverrideRole, "duplicate_override"},
        {MatchedSongRole, "matched_song"},
        {CandidatesRole, "candidates"},
        {ExportJobIdRole, "export_job_id"},
        {ExportStageRole, "export_stage"},
        {ExportProgressRole, "export_progress"},
        {ExportErrorRole, "export_error"},
        {OutputPathRole, "output_path"}
    };
}

int BulkMusicStudioController::matchedCount() const {
    int n = 0;
    for (const StudioRow& r : m_rows) {
        if (r.matchState == QStringLiteral("Matched")) ++n;
    }
    return n;
}

int BulkMusicStudioController::reviewCount() const {
    int n = 0;
    for (const StudioRow& r : m_rows) {
        if (r.matchState == QStringLiteral("Review")) ++n;
    }
    return n;
}

int BulkMusicStudioController::duplicateCount() const {
    int n = 0;
    for (const StudioRow& r : m_rows) {
        if (r.matchState == QStringLiteral("Duplicate")) ++n;
    }
    return n;
}

int BulkMusicStudioController::notFoundCount() const {
    int n = 0;
    for (const StudioRow& r : m_rows) {
        if (r.matchState == QStringLiteral("NotFound")) ++n;
    }
    return n;
}

int BulkMusicStudioController::checkedCount() const {
    int n = 0;
    for (const StudioRow& r : m_rows) {
        if (r.checked && !r.matchedSong.isEmpty()) ++n;
    }
    return n;
}

int BulkMusicStudioController::pendingSearchCount() const {
    int n = m_activeSearches;
    for (const StudioRow& r : m_rows) {
        if (r.matchState == QStringLiteral("Pending")) ++n;
    }
    return n;
}

bool BulkMusicStudioController::searching() const {
    return pendingSearchCount() > 0;
}

bool BulkMusicStudioController::autoDownloadHighConfidence() const {
    return m_config ? m_config->mp3StudioAutoDl() : false;
}

void BulkMusicStudioController::setAutoDownloadHighConfidence(bool enabled) {
    if (!m_config) return;
    m_config->setMp3StudioAutoDl(enabled);
    emit settingsChanged();
}

void BulkMusicStudioController::setPlaylistName(const QString& name) {
    const QString trimmed = name.trimmed();
    if (m_playlistName != trimmed) {
        m_playlistName = trimmed;
        scheduleSaveState();
        emit settingsChanged();
    }
}

bool BulkMusicStudioController::spotifyConnected() const {
    return m_spotify && m_spotify->hasApiCredentials();
}

bool BulkMusicStudioController::spotifyHasUserAuth() const {
    return m_spotify && m_spotify->hasUserOAuthToken();
}

QString BulkMusicStudioController::spotifyAuthMode() const {
    if (!spotifyConnected()) return QStringLiteral("none");
    return spotifyHasUserAuth() ? QStringLiteral("pkce") : QStringLiteral("client_credentials");
}

QStringList BulkMusicStudioController::previewCovers() const {
    QStringList out;
    QSet<QString> seen;
    for (const StudioRow& r : m_rows) {
        QString url = r.matchedSong.value(QStringLiteral("cover")).toString().trimmed();
        if (!url.startsWith(QStringLiteral("http"))) {
            url = r.matchedSong.value(QStringLiteral("image_url")).toString().trimmed();
        }
        if (!url.startsWith(QStringLiteral("http"))) {
            const QVariant imgV = r.matchedSong.value(QStringLiteral("image"));
            if (imgV.typeId() == QMetaType::QString) {
                url = imgV.toString().trimmed();
            } else if (imgV.canConvert<QVariantList>()) {
                const QVariantList arr = imgV.toList();
                for (int i = arr.size() - 1; i >= 0; --i) {
                    const QString u = arr.at(i).toMap().value(QStringLiteral("url")).toString().trimmed();
                    if (u.startsWith(QStringLiteral("http"))) {
                        url = u;
                        break;
                    }
                }
            }
        }
        if (!url.startsWith(QStringLiteral("http")) || seen.contains(url)) continue;
        seen.insert(url);
        out.append(url);
        if (out.size() >= 4) break;
    }
    return out;
}

int BulkMusicStudioController::totalDurationSec() const {
    int total = 0;
    for (const StudioRow& r : m_rows) {
        int sec = r.matchedSong.value(QStringLiteral("duration_sec")).toInt();
        if (sec <= 0) sec = r.matchedSong.value(QStringLiteral("duration")).toInt();
        if (sec <= 0) sec = r.req.durationSec;
        if (sec > 0) total += sec;
    }
    return total;
}

double BulkMusicStudioController::estimatedCheckedBytes() const {
    if (!m_exporter) return 0.0;
    const QVariantList songs = checkedMatchedSongs();
    if (songs.isEmpty()) return 0.0;
    return m_exporter->estimateBatchBytes(songs, m_exporter->bitrate());
}

void BulkMusicStudioController::copyTextToClipboard(const QString& text) {
    if (QClipboard* cb = QGuiApplication::clipboard()) {
        cb->setText(text);
        emit toastRequested(QStringLiteral("Copied redirect URI"));
    }
}

QString BulkMusicStudioController::spotifyClientId() const {
    return m_spotify ? m_spotify->clientId() : QString();
}

QString BulkMusicStudioController::spotifyRedirectUri() const {
    return m_spotify ? m_spotify->redirectUri() : QString();
}

void BulkMusicStudioController::setStatus(const QString& msg, bool isError) {
    m_statusMessage = msg;
    m_statusIsError = isError;
    emit statusChanged();
}

int BulkMusicStudioController::indexOfRow(const QString& rowId) const {
    for (int i = 0; i < m_rows.size(); ++i) {
        if (m_rows.at(i).rowId == rowId) return i;
    }
    return -1;
}

void BulkMusicStudioController::emitRowChanged(int row) {
    if (row < 0 || row >= m_rows.size()) return;
    const QModelIndex idx = index(row, 0);
    emit dataChanged(idx, idx);
}

int BulkMusicStudioController::appendRequests(const QList<ImportedTrackRequest>& reqs, const QString& suggestedName) {
    if (reqs.isEmpty()) return 0;
    if (!suggestedName.trimmed().isEmpty()) {
        m_playlistName = suggestedName.trimmed();
        emit settingsChanged();
    }

    const int startRow = m_rows.size();
    beginInsertRows(QModelIndex(), startRow, startRow + reqs.size() - 1);
    for (const ImportedTrackRequest& req : reqs) {
        StudioRow r;
        r.rowId = QStringLiteral("st_%1").arg(m_nextRowSeq++);
        r.req = req;
        r.matchState = QStringLiteral("Pending");
        m_rows.append(std::move(r));
    }
    endInsertRows();

    scheduleSaveState();
    emit summaryChanged();
    pumpSearchQueue();
    return reqs.size();
}

int BulkMusicStudioController::importBulkText(const QString& rawText, const QString& nameOverride) {
    const QList<ImportedTrackRequest> reqs = PlaylistImportParser::parseBulkText(rawText);
    if (reqs.isEmpty()) {
        setStatus(QStringLiteral("No song lines found — enter one song per line (e.g. Artist - Song)"), true);
        return 0;
    }
    const int n = appendRequests(reqs, nameOverride);
    setStatus(QStringLiteral("Searching %1 added song%2...").arg(n).arg(n == 1 ? "" : "s"), false);
    return n;
}

int BulkMusicStudioController::importLocalFile(const QString& localPathOrUrl) {
    QString path = localPathOrUrl.trimmed();
    if (path.startsWith(QStringLiteral("file:"), Qt::CaseInsensitive)) {
        path = QUrl(path).toLocalFile();
    }
    QFile f(path);
    if (!f.open(QIODevice::ReadOnly)) {
        setStatus(QStringLiteral("Could not open file: %1").arg(path), true);
        return 0;
    }
    const QByteArray bytes = f.readAll();
    const QFileInfo fi(path);
    const QString ext = fi.suffix().toLower();
    QList<ImportedTrackRequest> reqs;
    QString label = ext.toUpper();

    if (ext == QStringLiteral("csv")) {
        reqs = PlaylistImportParser::parseCsvContent(bytes, &label);
    } else if (ext == QStringLiteral("m3u") || ext == QStringLiteral("m3u8")) {
        reqs = PlaylistImportParser::parseM3uContent(bytes);
        label = QStringLiteral("M3U Playlist");
    } else {
        reqs = PlaylistImportParser::parseBulkText(QString::fromUtf8(bytes));
        label = QStringLiteral("Text List");
    }

    if (reqs.isEmpty()) {
        setStatus(QStringLiteral("No tracks found in %1").arg(fi.fileName()), true);
        return 0;
    }
    const int n = appendRequests(reqs, fi.completeBaseName());
    setStatus(QStringLiteral("Imported %1 tracks from %2 — matching...").arg(n).arg(label), false);
    emit toastRequested(QStringLiteral("Imported %1 tracks from %2").arg(n).arg(fi.fileName()));
    return n;
}

void BulkMusicStudioController::importSpotifyUrl(const QString& urlOrUri) {
    const QString pid = PlaylistImportParser::extractSpotifyPlaylistId(urlOrUri);
    if (pid.isEmpty()) {
        setStatus(QStringLiteral("Paste a valid Spotify playlist URL (open.spotify.com/playlist/...)"), true);
        return;
    }
    m_spotifyLoading = true;
    m_spotifyCredsNeeded = false;
    m_spotifyCredsReason.clear();
    setStatus(QStringLiteral("Fetching Spotify playlist..."), false);
    emit spotifyChanged();
    m_spotify->fetchPlaylist(pid, false);
}

void BulkMusicStudioController::connectSpotify(const QString& clientId) {
    m_spotifyLoading = true;
    setStatus(QStringLiteral("Opening browser for Spotify sign-in..."), false);
    emit spotifyChanged();
    m_spotify->startPkceLogin(clientId);
}

void BulkMusicStudioController::saveSpotifyClientCredentials(const QString& clientId, const QString& clientSecret) {
    m_spotifyLoading = true;
    setStatus(QStringLiteral("Verifying Spotify credentials & retrying playlist..."), false);
    emit spotifyChanged();
    m_spotify->saveClientCredentialsAndRetry(clientId, clientSecret);
}

void BulkMusicStudioController::dismissSpotifyCredentialsPrompt() {
    m_spotifyCredsNeeded = false;
    m_spotifyCredsReason.clear();
    emit spotifyChanged();
}

void BulkMusicStudioController::disconnectSpotify() {
    m_spotifyUserPlaylists.clear();
    m_spotifyCredsNeeded = false;
    m_spotifyCredsReason.clear();
    m_spotify->disconnectAndClear(false);
    setStatus(QStringLiteral("Spotify credentials cleared"), false);
    emit spotifyChanged();
}

void BulkMusicStudioController::loadSpotifyPlaylists() {
    if (!spotifyHasUserAuth()) {
        setStatus(QStringLiteral("Connect Spotify via PKCE to browse your playlists"), true);
        return;
    }
    m_spotifyLoading = true;
    emit spotifyChanged();
    m_spotify->fetchUserPlaylists();
}

void BulkMusicStudioController::importSpotifyPlaylist(const QString& playlistId, const QString& name) {
    if (playlistId.trimmed().isEmpty()) return;
    if (!name.trimmed().isEmpty()) {
        setPlaylistName(name);
    }
    m_spotifyLoading = true;
    setStatus(QStringLiteral("Loading Spotify playlist \"%1\"...").arg(name.isEmpty() ? playlistId : name), false);
    emit spotifyChanged();
    m_spotify->fetchPlaylist(playlistId, true);
}

void BulkMusicStudioController::importSpotifyLikedSongs() {
    if (!spotifyHasUserAuth()) {
        setStatus(QStringLiteral("Connect Spotify via PKCE to import Liked Songs"), true);
        return;
    }
    m_spotifyLoading = true;
    setStatus(QStringLiteral("Loading Spotify Liked Songs..."), false);
    emit spotifyChanged();
    m_spotify->fetchLikedSongs();
}

void BulkMusicStudioController::pumpSearchQueue() {
    if (!m_api) return;
    while (m_activeSearches < kMaxConcurrentSearches) {
        int nextIdx = -1;
        for (int i = 0; i < m_rows.size(); ++i) {
            if (m_rows.at(i).matchState == QStringLiteral("Pending")) {
                nextIdx = i;
                break;
            }
        }
        if (nextIdx < 0) break;
        runSearchForRow(nextIdx);
    }
    emit summaryChanged();
}

void BulkMusicStudioController::runSearchForRow(int idx) {
    if (idx < 0 || idx >= m_rows.size() || !m_api) return;
    StudioRow& r = m_rows[idx];
    const QString query = r.customQuery.trimmed().isEmpty() ? r.req.searchQuery() : r.customQuery.trimmed();
    if (query.isEmpty()) {
        r.matchState = QStringLiteral("NotFound");
        emitRowChanged(idx);
        return;
    }

    const QString cacheKey = query.toLower();
    if (m_queryCache.contains(cacheKey)) {
        applyCandidatesToRow(idx, m_queryCache.value(cacheKey));
        return;
    }

    r.matchState = QStringLiteral("Searching");
    emitRowChanged(idx);
    ++m_activeSearches;

    const QString rid = r.rowId;
    const QString path = QStringLiteral("/api/music/search/songs?q=%1&page=1&limit=8")
                             .arg(QString::fromUtf8(QUrl::toPercentEncoding(query)));

    m_api->requestMusicJson("GET", path, QJsonValue(), nullptr,
                            [this, rid, cacheKey](const QVariant& data, const QString& err) {
        --m_activeSearches;
        if (m_activeSearches < 0) m_activeSearches = 0;
        const int rowIdx = indexOfRow(rid);
        if (rowIdx < 0) {
            pumpSearchQueue();
            return;
        }
        if (!err.isEmpty()) {
            if (m_rows[rowIdx].searchRetries < 1) {
                ++m_rows[rowIdx].searchRetries;
                m_rows[rowIdx].matchState = QStringLiteral("Pending");
                emitRowChanged(rowIdx);
            } else {
                m_rows[rowIdx].matchState = QStringLiteral("NotFound");
                m_rows[rowIdx].matchScore = 0;
                emitRowChanged(rowIdx);
            }
            scheduleSaveState();
            pumpSearchQueue();
            return;
        }

        const QVariantList rawResults = data.toMap().value(QStringLiteral("results")).toList();
        QVariantList normalized;
        normalized.reserve(rawResults.size());
        for (const QVariant& rv : rawResults) {
            QVariantMap sm = rv.toMap();
            if (m_normalizer) sm = m_normalizer(sm);
            if (!sm.isEmpty()) normalized.append(sm);
        }
        m_queryCache.insert(cacheKey, normalized);
        applyCandidatesToRow(rowIdx, normalized);
        pumpSearchQueue();
    }, this);
}

void BulkMusicStudioController::applyCandidatesToRow(int idx, const QVariantList& songs) {
    if (idx < 0 || idx >= m_rows.size()) return;
    StudioRow& r = m_rows[idx];

    struct Scored {
        int score = 0;
        QVariantMap song;
    };
    QList<Scored> scored;
    scored.reserve(songs.size());
    for (const QVariant& v : songs) {
        const QVariantMap sm = v.toMap();
        const int sc = PlaylistImportParser::scoreCandidate(r.req, sm);
        QVariantMap annotated = sm;
        annotated.insert(QStringLiteral("match_score"), sc);
        scored.append({sc, annotated});
    }
    std::sort(scored.begin(), scored.end(), [](const Scored& a, const Scored& b) {
        return a.score > b.score;
    });

    QVariantList top5;
    for (int i = 0; i < scored.size() && i < 5; ++i) {
        top5.append(scored.at(i).song);
    }
    r.candidates = top5;
    r.duplicateOverride = false;

    if (top5.isEmpty() || scored.first().score < 45) {
        r.matchedSong.clear();
        r.matchScore = scored.isEmpty() ? 0 : scored.first().score;
        r.matchState = QStringLiteral("NotFound");
        r.checked = false;
    } else {
        r.matchedSong = scored.first().song;
        r.matchScore = scored.first().score;
        r.matchState = (r.matchScore >= kMatchedThreshold) ? QStringLiteral("Matched") : QStringLiteral("Review");
        r.checked = (r.matchScore >= kMatchedThreshold);
    }

    recomputeDuplicates();
    scheduleSaveState();

    // Optional hands-free auto-queue when high confidence match arrives (only if not duplicate!)
    const int refreshedIdx = indexOfRow(r.rowId);
    if (refreshedIdx >= 0 && autoDownloadHighConfidence()) {
        const StudioRow& rr = m_rows.at(refreshedIdx);
        if (rr.matchState == QStringLiteral("Matched") && rr.matchScore >= kAutoDlThreshold &&
            rr.checked && rr.exportJobId.isEmpty()) {
            enqueueSingleAutoDownload(refreshedIdx);
        }
    }
}

void BulkMusicStudioController::recomputeDuplicates() {
    if (m_rows.isEmpty()) {
        emit summaryChanged();
        return;
    }

    const bool skipDup = m_exporter ? m_exporter->skipDuplicates() : true;
    const QString destDir = m_exporter ? m_exporter->exportDir() : QString();
    const FolderIndex fIdx = (skipDup && !destDir.isEmpty()) ? SongDeduplicator::loadFolderIndex(destDir) : FolderIndex();

    QList<SongFingerprint> seenFps;
    QList<int> seenRowNum;

    for (int i = 0; i < m_rows.size(); ++i) {
        StudioRow& r = m_rows[i];
        if (r.matchState == QStringLiteral("Pending") || r.matchState == QStringLiteral("Searching") ||
            r.matchState == QStringLiteral("NotFound") || r.matchedSong.isEmpty()) {
            r.duplicateReason.clear();
            continue;
        }

        const SongFingerprint fp = SongDeduplicator::computeFingerprint(r.matchedSong);
        QString existingFile;
        int seenIdx = -1;
        bool isBatchDup = skipDup && SongDeduplicator::matchesAny(fp, seenFps, &seenIdx);
        bool isFolderDup = skipDup && SongDeduplicator::matchesAny(fp, fIdx.entries, &existingFile);

        if ((isBatchDup || isFolderDup) && !r.duplicateOverride) {
            r.matchState = QStringLiteral("Duplicate");
            r.duplicateReason = isBatchDup
                                    ? QStringLiteral("Duplicate of #%1").arg(seenRowNum.at(seenIdx))
                                    : QStringLiteral("Already in folder");
            r.checked = false;
        } else {
            r.duplicateReason = r.duplicateOverride && (isBatchDup || isFolderDup)
                                    ? QStringLiteral("Kept manually")
                                    : QString();
            if (r.matchState == QStringLiteral("Duplicate")) {
                r.matchState = (r.matchScore >= kMatchedThreshold) ? QStringLiteral("Matched") : QStringLiteral("Review");
            }
            if (!isBatchDup) {
                seenFps.append(fp);
                seenRowNum.append(i + 1);
            }
        }
        emitRowChanged(i);
    }
    emit summaryChanged();
}

void BulkMusicStudioController::setRowChecked(const QString& rowId, bool checked) {
    const int idx = indexOfRow(rowId);
    if (idx < 0) return;
    if (checked && m_rows.at(idx).matchedSong.isEmpty()) return;
    m_rows[idx].checked = checked;
    emitRowChanged(idx);
    scheduleSaveState();
    emit summaryChanged();
}

void BulkMusicStudioController::setAllChecked(bool checked, const QString& filterState) {
    for (int i = 0; i < m_rows.size(); ++i) {
        StudioRow& r = m_rows[i];
        if (r.matchedSong.isEmpty()) continue;
        if (filterState != QStringLiteral("all") && r.matchState.compare(filterState, Qt::CaseInsensitive) != 0) {
            continue;
        }
        if (checked && r.matchState == QStringLiteral("Duplicate") && !r.duplicateOverride) continue;
        r.checked = checked;
        emitRowChanged(i);
    }
    scheduleSaveState();
    emit summaryChanged();
}

void BulkMusicStudioController::setPartChecked(int startIdx, int endIdx, bool checked) {
    const int lo = qMax(0, startIdx);
    const int hi = qMin<int>(m_rows.size(), endIdx);
    for (int i = lo; i < hi; ++i) {
        StudioRow& r = m_rows[i];
        if (r.matchedSong.isEmpty()) continue;
        if (checked && r.matchState == QStringLiteral("Duplicate") && !r.duplicateOverride) continue;
        r.checked = checked;
        emitRowChanged(i);
    }
    scheduleSaveState();
    emit summaryChanged();
}

void BulkMusicStudioController::keepDuplicate(const QString& rowId) {
    const int idx = indexOfRow(rowId);
    if (idx < 0) return;
    m_rows[idx].duplicateOverride = true;
    m_rows[idx].checked = !m_rows[idx].matchedSong.isEmpty();
    recomputeDuplicates();
    scheduleSaveState();
}

void BulkMusicStudioController::swapCandidate(const QString& rowId, int candidateIndex) {
    const int idx = indexOfRow(rowId);
    if (idx < 0) return;
    StudioRow& r = m_rows[idx];
    if (candidateIndex < 0 || candidateIndex >= r.candidates.size()) return;
    const QVariantMap picked = r.candidates.at(candidateIndex).toMap();
    r.matchedSong = picked;
    r.matchScore = picked.value(QStringLiteral("match_score"), 90).toInt();
    r.matchState = QStringLiteral("Matched");
    r.duplicateOverride = false;
    r.checked = true;
    recomputeDuplicates();
    scheduleSaveState();
}

void BulkMusicStudioController::rematchRow(const QString& rowId, const QString& customQuery) {
    const int idx = indexOfRow(rowId);
    if (idx < 0) return;
    StudioRow& r = m_rows[idx];
    r.customQuery = customQuery.trimmed();
    r.searchRetries = 0;
    r.duplicateOverride = false;
    r.matchState = QStringLiteral("Pending");
    emitRowChanged(idx);
    pumpSearchQueue();
}

void BulkMusicStudioController::removeRow(const QString& rowId) {
    const int idx = indexOfRow(rowId);
    if (idx < 0) return;
    beginRemoveRows(QModelIndex(), idx, idx);
    m_rows.removeAt(idx);
    endRemoveRows();
    recomputeDuplicates();
    scheduleSaveState();
}

void BulkMusicStudioController::retryUnmatched() {
    int count = 0;
    for (int i = 0; i < m_rows.size(); ++i) {
        if (m_rows.at(i).matchState == QStringLiteral("NotFound")) {
            m_rows[i].searchRetries = 0;
            m_rows[i].matchState = QStringLiteral("Pending");
            emitRowChanged(i);
            ++count;
        }
    }
    if (count > 0) pumpSearchQueue();
}

void BulkMusicStudioController::clearAll() {
    beginResetModel();
    m_rows.clear();
    m_jobToRowId.clear();
    m_playlistName.clear();
    endResetModel();
    m_statusMessage.clear();
    m_statusIsError = false;
    scheduleSaveState();
    emit statusChanged();
    emit settingsChanged();
    emit summaryChanged();
}

QVariantList BulkMusicStudioController::checkedMatchedSongs() const {
    QVariantList out;
    for (const StudioRow& r : m_rows) {
        if (r.checked && !r.matchedSong.isEmpty()) {
            out.append(r.matchedSong);
        }
    }
    return out;
}

void BulkMusicStudioController::enqueueSingleAutoDownload(int idx) {
    if (!m_exporter || idx < 0 || idx >= m_rows.size()) return;
    StudioRow& r = m_rows[idx];
    QVariantMap overrides;
    overrides.insert(QStringLiteral("skipDuplicates"), true);
    const QVariantMap res = m_exporter->enqueueBatchDetailed({r.matchedSong}, m_playlistName, overrides);
    const QVariantMap jobMap = res.value(QStringLiteral("job_map")).toMap();
    const QString sid = r.matchedSong.value(QStringLiteral("id")).toString();
    const QString jid = jobMap.value(sid).toString();
    if (!jid.isEmpty()) {
        r.exportJobId = jid;
        r.exportStage = QStringLiteral("Queued");
        m_jobToRowId.insert(jid, r.rowId);
        emitRowChanged(idx);
    }
}

void BulkMusicStudioController::clearCompletedRows() {
    int removed = 0;
    for (int i = m_rows.size() - 1; i >= 0; --i) {
        if (m_rows.at(i).exportStage == QStringLiteral("Done")) {
            const QString jid = m_rows.at(i).exportJobId;
            if (!jid.isEmpty()) m_jobToRowId.remove(jid);
            beginRemoveRows(QModelIndex(), i, i);
            m_rows.removeAt(i);
            endRemoveRows();
            ++removed;
        }
    }
    if (removed > 0) {
        if (m_rows.isEmpty() && !m_playlistName.isEmpty()) {
            m_playlistName.clear();
            emit settingsChanged();
        }
        if (m_exporter && !m_exporter->active() && m_exporter->failedCount() == 0) {
            m_exporter->clearCompleted();
        }
        const QString msg = QStringLiteral("Cleared %1 downloaded song%2").arg(removed).arg(removed == 1 ? "" : "s");
        setStatus(msg, false);
        emit toastRequested(msg);
        scheduleSaveState();
        emit summaryChanged();
    }
}

int BulkMusicStudioController::downloadPartAsMp3(int startIdx, int endIdx, const QVariantMap& overrides) {
    if (!m_exporter) return 0;
    m_autoClearTimer.stop();
    const int lo = qMax(0, startIdx);
    const int hi = qMin<int>(m_rows.size(), endIdx);
    QVariantList songs;
    QList<int> rowIndices;
    for (int i = lo; i < hi; ++i) {
        const StudioRow& r = m_rows.at(i);
        if (r.matchedSong.isEmpty()) continue;
        if (r.matchState == QStringLiteral("Duplicate") && !r.duplicateOverride) continue;
        songs.append(r.matchedSong);
        rowIndices.append(i);
    }
    if (songs.isEmpty()) {
        setStatus(QStringLiteral("No matched songs available in this part"), true);
        return 0;
    }

    const QVariantMap res = m_exporter->enqueueBatchDetailed(songs, m_playlistName, overrides);
    const QVariantMap jobMap = res.value(QStringLiteral("job_map")).toMap();
    for (int idx : rowIndices) {
        StudioRow& r = m_rows[idx];
        const QString sid = r.matchedSong.value(QStringLiteral("id")).toString();
        const QString jid = jobMap.value(sid).toString();
        if (!jid.isEmpty()) {
            r.exportJobId = jid;
            r.exportStage = QStringLiteral("Queued");
            m_jobToRowId.insert(jid, r.rowId);
            emitRowChanged(idx);
        }
    }
    const int queued = res.value(QStringLiteral("queued")).toInt();
    setStatus(QStringLiteral("Part queued: %1 track%2 sent to MP3 Export (songs %3\u2013%4)")
                  .arg(queued).arg(queued == 1 ? "" : "s").arg(lo + 1).arg(hi), false);
    scheduleSaveState();
    emit summaryChanged();
    return queued;
}

int BulkMusicStudioController::downloadCheckedAsMp3(const QVariantMap& overrides) {
    if (!m_exporter) return 0;
    m_autoClearTimer.stop();
    const QVariantList songs = checkedMatchedSongs();
    if (songs.isEmpty()) {
        setStatus(QStringLiteral("Check at least one matched song to download"), true);
        return 0;
    }

    const QVariantMap res = m_exporter->enqueueBatchDetailed(songs, m_playlistName, overrides);
    const QVariantMap jobMap = res.value(QStringLiteral("job_map")).toMap();
    for (int i = 0; i < m_rows.size(); ++i) {
        StudioRow& r = m_rows[i];
        if (!r.checked || r.matchedSong.isEmpty()) continue;
        const QString sid = r.matchedSong.value(QStringLiteral("id")).toString();
        const QString jid = jobMap.value(sid).toString();
        if (!jid.isEmpty()) {
            r.exportJobId = jid;
            r.exportStage = QStringLiteral("Queued");
            m_jobToRowId.insert(jid, r.rowId);
            emitRowChanged(i);
        }
    }
    const int queued = res.value(QStringLiteral("queued")).toInt();
    setStatus(QStringLiteral("Sent %1 track%2 to MP3 Export queue").arg(queued).arg(queued == 1 ? "" : "s"), false);
    scheduleSaveState();
    emit summaryChanged();
    return queued;
}

void BulkMusicStudioController::saveCheckedAsAuroraPlaylist(const QString& name, const QString& description) {
    if (!m_api) {
        const QString msg = QStringLiteral("Server connection unavailable");
        setStatus(msg, true);
        emit toastRequested(msg);
        return;
    }
    if (m_savingPlaylist) {
        emit toastRequested(QStringLiteral("Already saving playlist..."));
        return;
    }
    QVariantList songs = checkedMatchedSongs();
    if (songs.isEmpty()) {
        const QString msg = QStringLiteral("No matched songs selected to save");
        setStatus(msg, true);
        emit toastRequested(msg);
        return;
    }
    songs = SongDeduplicator::dedupeTrackList(songs);
    const QString plName = name.trimmed().isEmpty()
                               ? (m_playlistName.isEmpty() ? QStringLiteral("Imported Playlist") : m_playlistName)
                               : name.trimmed();

    m_savingPlaylist = true;
    m_saveProgressText = QStringLiteral("Creating \"%1\"...").arg(plName);
    emit toastRequested(QStringLiteral("Saving \"%1\" (%2 songs) to Library...").arg(plName).arg(songs.size()));
    emit summaryChanged();

    QJsonObject body;
    body.insert(QStringLiteral("name"), plName);
    body.insert(QStringLiteral("description"), description.trimmed().isEmpty()
                                                   ? QStringLiteral("Imported via AuroraPlay MP3 Studio")
                                                   : description.trimmed());

    m_api->requestMusicJson("POST", QStringLiteral("/api/music/library/playlists"), body, nullptr,
                            [this, plName, songs](const QVariant& data, const QString& err) {
        if (!err.isEmpty()) {
            qWarning() << "[MP3Studio] create playlist failed:" << plName << err;
            m_savingPlaylist = false;
            m_saveProgressText.clear();
            setStatus(err, true);
            emit toastRequested(QStringLiteral("Save to Library failed: %1").arg(err));
            emit summaryChanged();
            return;
        }
        const QVariantMap dm = data.toMap();
        qint64 pid = dm.value(QStringLiteral("id")).toLongLong();
        if (pid <= 0) pid = dm.value(QStringLiteral("playlist")).toMap().value(QStringLiteral("id")).toLongLong();
        if (pid <= 0) {
            qWarning() << "[MP3Studio] create playlist returned invalid id:" << dm;
            m_savingPlaylist = false;
            m_saveProgressText.clear();
            const QString msg = QStringLiteral("Server did not return new playlist ID");
            setStatus(msg, true);
            emit toastRequested(msg);
            emit summaryChanged();
            return;
        }
        pushNextPlaylistSong(pid, plName, songs, songs.size(), 0, 0, QString());
    }, this);
}

void BulkMusicStudioController::pushNextPlaylistSong(qint64 playlistId, const QString& name,
                                                     QVariantList remaining, int total, int added,
                                                     int failed, QString firstError) {
    if (remaining.isEmpty()) {
        m_savingPlaylist = false;
        m_saveProgressText.clear();
        if (added > 0 && m_refreshLibCb) m_refreshLibCb();
        QString msg;
        if (added == 0 && failed > 0) {
            msg = QStringLiteral("Could not save songs to \"%1\": %2").arg(name, firstError);
            setStatus(msg, true);
        } else if (failed > 0) {
            msg = QStringLiteral("Saved \"%1\" (%2/%3 songs — %4 failed)").arg(name).arg(added).arg(total).arg(failed);
            setStatus(msg, false);
        } else {
            msg = QStringLiteral("Saved \"%1\" (%2 songs) to Aurora Music").arg(name).arg(added);
            setStatus(msg, false);
        }
        emit toastRequested(msg);
        emit playlistSaved(name, added);
        emit summaryChanged();
        return;
    }

    const QVariantMap song = remaining.takeFirst().toMap();
    const QString sid = song.value(QStringLiteral("id")).toString();
    m_saveProgressText = QStringLiteral("Saving %1/%2...").arg(total - remaining.size()).arg(total);
    emit summaryChanged();

    if (sid.isEmpty() || !m_api) {
        pushNextPlaylistSong(playlistId, name, std::move(remaining), total, added, failed + 1,
                             firstError.isEmpty() ? QStringLiteral("missing song id") : firstError);
        return;
    }

    // Match MusicController::stripToServerSong / Go Song struct exactly so album, artists, image & download_url persist cleanly.
    QJsonObject cleanSong;
    for (const char* k : {"id", "source", "name", "type", "year", "release_date",
                          "duration", "label", "explicit_content", "play_count",
                          "language", "has_lyrics", "lyrics_id", "url", "copyright",
                          "album", "artists", "image", "download_url", "proxy_url"}) {
        const QString key = QString::fromLatin1(k);
        if (song.contains(key)) {
            cleanSong.insert(key, QJsonValue::fromVariant(song.value(key)));
        }
    }
    if (!cleanSong.contains(QStringLiteral("duration")) && song.contains(QStringLiteral("duration_sec"))) {
        cleanSong.insert(QStringLiteral("duration"), song.value(QStringLiteral("duration_sec")).toInt());
    }
    // Keep body comfortably under the server's 16 KB MaxBytesReader cap
    if (QJsonDocument(cleanSong).toJson(QJsonDocument::Compact).size() > 12000 &&
        cleanSong.contains(QStringLiteral("artists"))) {
        QJsonObject arts = cleanSong.value(QStringLiteral("artists")).toObject();
        arts.remove(QStringLiteral("all"));
        cleanSong.insert(QStringLiteral("artists"), arts);
    }

    QJsonObject body;
    body.insert(QStringLiteral("song_id"), sid);
    body.insert(QStringLiteral("song"), cleanSong);
    m_api->requestMusicJson("POST", QStringLiteral("/api/music/library/playlists/%1/songs").arg(playlistId),
                            body, nullptr,
                            [this, playlistId, name, remaining = std::move(remaining), total, added, failed, firstError, sid](const QVariant&, const QString& err) mutable {
        if (!err.isEmpty()) {
            qWarning() << "[MP3Studio] save song failed:" << sid << err;
            if (firstError.isEmpty()) firstError = err;
            pushNextPlaylistSong(playlistId, name, std::move(remaining), total, added, failed + 1, std::move(firstError));
            return;
        }
        pushNextPlaylistSong(playlistId, name, std::move(remaining), total, added + 1, failed, std::move(firstError));
    }, this);
}

void BulkMusicStudioController::playCheckedAll() {
    if (!m_playAllCb) return;
    const QVariantList songs = checkedMatchedSongs();
    if (songs.isEmpty()) {
        setStatus(QStringLiteral("No matched songs selected to play"), true);
        return;
    }
    m_playAllCb(songs, m_playlistName.isEmpty() ? QStringLiteral("MP3 Studio") : m_playlistName);
}

QString BulkMusicStudioController::statePath() const {
    if (!m_config) return {};
    return QDir(m_config->configDir()).filePath(QStringLiteral("mp3_studio_state.json"));
}

void BulkMusicStudioController::scheduleSaveState() {
    m_dirty = true;
    m_saveTimer.start();
}

void BulkMusicStudioController::flushSaveState() {
    m_saveTimer.stop();
    if (!m_dirty) return;
    const QString p = statePath();
    if (p.isEmpty()) return;

    QJsonArray arr;
    for (const StudioRow& r : m_rows) {
        QJsonObject o;
        o.insert(QStringLiteral("row_id"), r.rowId);
        o.insert(QStringLiteral("raw_line"), r.req.rawLine);
        o.insert(QStringLiteral("title"), r.req.title);
        o.insert(QStringLiteral("artist"), r.req.artist);
        o.insert(QStringLiteral("album"), r.req.album);
        o.insert(QStringLiteral("year"), r.req.year);
        o.insert(QStringLiteral("duration_sec"), r.req.durationSec);
        o.insert(QStringLiteral("spotify_id"), r.req.spotifyId);
        o.insert(QStringLiteral("checked"), r.checked);
        const QString savedState = (r.matchState == QStringLiteral("Searching")) ? QStringLiteral("Pending") : r.matchState;
        o.insert(QStringLiteral("match_state"), savedState);
        o.insert(QStringLiteral("match_score"), r.matchScore);
        o.insert(QStringLiteral("duplicate_reason"), r.duplicateReason);
        o.insert(QStringLiteral("duplicate_override"), r.duplicateOverride);
        o.insert(QStringLiteral("custom_query"), r.customQuery);
        if (!r.matchedSong.isEmpty()) o.insert(QStringLiteral("matched_song"), QJsonObject::fromVariantMap(r.matchedSong));
        if (!r.candidates.isEmpty()) {
            QJsonArray ca;
            for (const QVariant& cv : r.candidates) ca.append(QJsonObject::fromVariantMap(cv.toMap()));
            o.insert(QStringLiteral("candidates"), ca);
        }
        arr.append(o);
    }

    QJsonObject root;
    root.insert(QStringLiteral("playlist_name"), m_playlistName);
    root.insert(QStringLiteral("rows"), arr);

    QSaveFile sf(p);
    if (sf.open(QIODevice::WriteOnly | QIODevice::Truncate)) {
        sf.write(QJsonDocument(root).toJson(QJsonDocument::Compact));
        sf.commit();
        m_dirty = false;
    }
}

void BulkMusicStudioController::loadState() {
    const QString p = statePath();
    if (p.isEmpty()) return;
    QFile f(p);
    if (!f.open(QIODevice::ReadOnly)) return;
    const QJsonDocument doc = QJsonDocument::fromJson(f.readAll());
    if (!doc.isObject()) return;
    const QJsonObject root = doc.object();
    m_playlistName = root.value(QStringLiteral("playlist_name")).toString();

    const QJsonArray arr = root.value(QStringLiteral("rows")).toArray();
    for (const QJsonValue& v : arr) {
        const QJsonObject o = v.toObject();
        StudioRow r;
        r.rowId = o.value(QStringLiteral("row_id")).toString();
        if (r.rowId.isEmpty()) r.rowId = QStringLiteral("st_%1").arg(m_nextRowSeq++);
        else ++m_nextRowSeq;
        r.req.rawLine = o.value(QStringLiteral("raw_line")).toString();
        r.req.title = o.value(QStringLiteral("title")).toString();
        r.req.artist = o.value(QStringLiteral("artist")).toString();
        r.req.album = o.value(QStringLiteral("album")).toString();
        r.req.year = o.value(QStringLiteral("year")).toString();
        r.req.durationSec = o.value(QStringLiteral("duration_sec")).toInt();
        r.req.spotifyId = o.value(QStringLiteral("spotify_id")).toString();
        r.checked = o.value(QStringLiteral("checked")).toBool();
        r.matchState = o.value(QStringLiteral("match_state")).toString(QStringLiteral("Pending"));
        r.matchScore = o.value(QStringLiteral("match_score")).toInt();
        r.duplicateReason = o.value(QStringLiteral("duplicate_reason")).toString();
        r.duplicateOverride = o.value(QStringLiteral("duplicate_override")).toBool();
        r.customQuery = o.value(QStringLiteral("custom_query")).toString();
        r.matchedSong = o.value(QStringLiteral("matched_song")).toObject().toVariantMap();
        for (const QJsonValue& cv : o.value(QStringLiteral("candidates")).toArray()) {
            r.candidates.append(cv.toObject().toVariantMap());
        }
        m_rows.append(std::move(r));
    }
    emit summaryChanged();
}
