#include "core/MusicMp3Exporter.hpp"

#include "core/AppConfigStore.hpp"
#include "core/AuroraApiClient.hpp"
#include "core/DownloadManager.hpp"
#include "core/Id3TagWriter.hpp"
#include "core/RemovableDrives.hpp"
#include "core/SongDeduplicator.hpp"
#include "player/MpvLibrary.hpp"

#include <QDesktopServices>
#include <QDir>
#include <QFile>
#include <QFileInfo>
#include <QNetworkReply>
#include <QProcess>
#include <QStandardPaths>
#include <QUrl>
#include <algorithm>
#include <vector>

namespace {

constexpr int kMaxConcurrentDownloads = 2;
constexpr int kMaxConcurrentEncodes = 2;
constexpr qint64 kMinValidAudioBytes = 4096;

bool isTerminalStage(const QString& s) {
    return s == QStringLiteral("Done") ||
           s == QStringLiteral("Failed") ||
           s == QStringLiteral("Skipped") ||
           s == QStringLiteral("Duplicate") ||
           s == QStringLiteral("Cancelled");
}

bool isDownloadingStage(const QString& s) {
    return s == QStringLiteral("Downloading");
}

bool isEncodingStage(const QString& s) {
    return s == QStringLiteral("Converting") ||
           s == QStringLiteral("Tagging") ||
           s == QStringLiteral("Copying");
}

QString extractYearString(const QVariantMap& song) {
    const QString y = song.value(QStringLiteral("year")).toString().trimmed();
    if (y.size() >= 4) return y.left(4);
    const QString rel = song.value(QStringLiteral("release_date")).toString().trimmed();
    if (rel.size() >= 4) return rel.left(4);
    return {};
}

QString extractCoverUrl(const QVariantMap& song) {
    const QString c = song.value(QStringLiteral("cover")).toString().trimmed();
    if (!c.isEmpty()) return c;
    const QString img = song.value(QStringLiteral("image")).toString().trimmed();
    if (!img.isEmpty()) return img;
    return {};
}

} // namespace

MusicMp3Exporter::MusicMp3Exporter(AppConfigStore* config, AuroraApiClient* api, QObject* parent)
    : QAbstractListModel(parent),
      m_config(config),
      m_api(api) {
    m_encodePool.setMaxThreadCount(kMaxConcurrentEncodes);
    QDir().mkpath(tempWorkDir());
    refreshDrives();
}

MusicMp3Exporter::~MusicMp3Exporter() {
    for (ExportJob& job : m_jobs) {
        if (job.cancelFlag) job.cancelFlag->store(true);
        if (job.activeReply) {
            job.activeReply->abort();
            job.activeReply->deleteLater();
            job.activeReply = nullptr;
        }
        if (job.coverReply) {
            job.coverReply->abort();
            job.coverReply->deleteLater();
            job.coverReply = nullptr;
        }
        if (job.tempMediaFile) {
            job.tempMediaFile->close();
            delete job.tempMediaFile;
            job.tempMediaFile = nullptr;
        }
    }
    m_encodePool.waitForDone(5000);
    for (ExportJob& job : m_jobs) {
        cleanupJobTemps(job);
    }
}

QString MusicMp3Exporter::tempWorkDir() const {
    QString base = m_config ? m_config->configDir() : QString();
    if (base.isEmpty()) {
        base = QStandardPaths::writableLocation(QStandardPaths::AppLocalDataLocation);
    }
    if (base.isEmpty()) {
        base = QDir::tempPath() + QStringLiteral("/auroraplay-mp3");
    }
    return QDir(base).filePath(QStringLiteral("mp3_tmp"));
}

int MusicMp3Exporter::rowCount(const QModelIndex& parent) const {
    if (parent.isValid()) return 0;
    return m_jobs.size();
}

QVariant MusicMp3Exporter::data(const QModelIndex& index, int role) const {
    if (!index.isValid() || index.row() < 0 || index.row() >= m_jobs.size()) return {};
    const ExportJob& j = m_jobs.at(index.row());
    switch (role) {
    case JobIdRole: return j.jobId;
    case SongIdRole: return j.songId;
    case TitleRole: return j.title;
    case ArtistRole: return j.artist;
    case AlbumRole: return j.album;
    case CoverUrlRole: return j.coverUrl;
    case TrackNumberRole: return j.trackNumber;
    case StageRole: return j.stage;
    case ProgressRole: return j.progress;
    case OutputPathRole: return j.outputPath;
    case DestDirRole: return j.destDir;
    case ErrorRole: return j.error;
    default: return {};
    }
}

QHash<int, QByteArray> MusicMp3Exporter::roleNames() const {
    return {
        {JobIdRole, "job_id"},
        {SongIdRole, "song_id"},
        {TitleRole, "title"},
        {ArtistRole, "artist"},
        {AlbumRole, "album"},
        {CoverUrlRole, "cover_url"},
        {TrackNumberRole, "track_number"},
        {StageRole, "stage"},
        {ProgressRole, "progress"},
        {OutputPathRole, "output_path"},
        {DestDirRole, "dest_dir"},
        {ErrorRole, "error"}
    };
}

bool MusicMp3Exporter::active() const {
    return activeCount() > 0;
}

int MusicMp3Exporter::completedCount() const {
    int n = 0;
    for (const ExportJob& j : m_jobs) {
        if (j.stage == QStringLiteral("Done") || j.stage == QStringLiteral("Skipped") ||
            j.stage == QStringLiteral("Duplicate")) ++n;
    }
    return n;
}

int MusicMp3Exporter::failedCount() const {
    int n = 0;
    for (const ExportJob& j : m_jobs) {
        if (j.stage == QStringLiteral("Failed")) ++n;
    }
    return n;
}

int MusicMp3Exporter::activeCount() const {
    int n = 0;
    for (const ExportJob& j : m_jobs) {
        if (!isTerminalStage(j.stage)) ++n;
    }
    return n;
}

double MusicMp3Exporter::overallProgress() const {
    if (m_jobs.isEmpty()) return 0.0;
    double sum = 0.0;
    for (const ExportJob& j : m_jobs) {
        if (isTerminalStage(j.stage)) sum += 1.0;
        else sum += qBound(0.0, j.progress, 1.0);
    }
    return sum / static_cast<double>(m_jobs.size());
}

QString MusicMp3Exporter::currentStageText() const {
    for (const ExportJob& j : m_jobs) {
        if (j.stage == QStringLiteral("Copying")) {
            return QStringLiteral("Copying \"%1\"").arg(j.title);
        }
    }
    for (const ExportJob& j : m_jobs) {
        if (j.stage == QStringLiteral("Tagging") || j.stage == QStringLiteral("Converting")) {
            return QStringLiteral("%1 \"%2\"").arg(j.stage, j.title);
        }
    }
    for (const ExportJob& j : m_jobs) {
        if (j.stage == QStringLiteral("Downloading")) {
            return QStringLiteral("Downloading \"%1\"").arg(j.title);
        }
    }
    if (activeCount() > 0) return QStringLiteral("Preparing MP3 queue...");
    if (completedCount() > 0) {
        return failedCount() > 0
                   ? QStringLiteral("%1 exported \u2022 %2 failed").arg(completedCount()).arg(failedCount())
                   : QStringLiteral("%1 MP3s ready").arg(completedCount());
    }
    return {};
}

QString MusicMp3Exporter::exportDir() const {
    return m_config ? m_config->mp3ExportDir() : QString();
}

QString MusicMp3Exporter::defaultExportDir() const {
    return m_config ? m_config->defaultMp3ExportDir() : QString();
}

void MusicMp3Exporter::setExportDir(const QString& dir) {
    if (!m_config) return;
    const QString clean = QDir::cleanPath(dir.trimmed());
    if (clean.isEmpty()) return;
    m_config->setMp3ExportDir(clean);
    updateDestinationMeta();
    emit settingsChanged();
    emit drivesChanged();
}

QStringList MusicMp3Exporter::savedFolders() const {
    return m_config ? m_config->mp3SavedFolders() : QStringList();
}

int MusicMp3Exporter::bitrate() const {
    return m_config ? m_config->mp3Bitrate() : 320;
}

void MusicMp3Exporter::setBitrate(int kbps) {
    if (!m_config) return;
    m_config->setMp3Bitrate(kbps);
    emit settingsChanged();
}

bool MusicMp3Exporter::embedArt() const {
    return m_config ? m_config->mp3EmbedArt() : true;
}

void MusicMp3Exporter::setEmbedArt(bool enabled) {
    if (!m_config) return;
    m_config->setMp3EmbedArt(enabled);
    emit settingsChanged();
}

bool MusicMp3Exporter::carStereoMode() const {
    return m_config ? m_config->mp3CarStereoMode() : false;
}

void MusicMp3Exporter::setCarStereoMode(bool enabled) {
    if (!m_config) return;
    m_config->setMp3CarStereoMode(enabled);
    emit settingsChanged();
}

QString MusicMp3Exporter::folderLayout() const {
    return m_config ? m_config->mp3FolderLayout() : QStringLiteral("collection");
}

void MusicMp3Exporter::setFolderLayout(const QString& layout) {
    if (!m_config) return;
    m_config->setMp3FolderLayout(layout);
    emit settingsChanged();
}

bool MusicMp3Exporter::prefixTrackNumber() const {
    return m_config ? m_config->mp3PrefixTrackNumber() : false;
}

void MusicMp3Exporter::setPrefixTrackNumber(bool enabled) {
    if (!m_config) return;
    m_config->setMp3PrefixTrackNumber(enabled);
    emit settingsChanged();
}

bool MusicMp3Exporter::writeM3uPlaylist() const {
    return m_config ? m_config->mp3WriteM3u() : false;
}

void MusicMp3Exporter::setWriteM3uPlaylist(bool enabled) {
    if (!m_config) return;
    m_config->setMp3WriteM3u(enabled);
    emit settingsChanged();
}

bool MusicMp3Exporter::skipExisting() const {
    return m_config ? m_config->mp3SkipExisting() : true;
}

void MusicMp3Exporter::setSkipExisting(bool enabled) {
    if (!m_config) return;
    m_config->setMp3SkipExisting(enabled);
    emit settingsChanged();
}

bool MusicMp3Exporter::skipDuplicates() const {
    return m_config ? m_config->mp3SkipDuplicates() : true;
}

void MusicMp3Exporter::setSkipDuplicates(bool enabled) {
    if (!m_config) return;
    m_config->setMp3SkipDuplicates(enabled);
    emit settingsChanged();
}

bool MusicMp3Exporter::continueNumbering() const {
    return m_config ? m_config->mp3ContinueNumbering() : true;
}

void MusicMp3Exporter::setContinueNumbering(bool enabled) {
    if (!m_config) return;
    m_config->setMp3ContinueNumbering(enabled);
    emit settingsChanged();
    emit drivesChanged();
}

int MusicMp3Exporter::nextTrackNumberPreview() const {
    if (!continueNumbering()) return 1;
    const QString d = exportDir();
    if (d.isEmpty()) return 1;
    return SongDeduplicator::detectNextTrackNumber(d);
}

void MusicMp3Exporter::setCandidateResolver(CandidateResolver resolver) {
    m_resolver = std::move(resolver);
}

void MusicMp3Exporter::refreshDrives() {
    m_removableDrives = RemovableDrives::listRemovableDrivesAsVariant();
    updateDestinationMeta();
    emit drivesChanged();
}

void MusicMp3Exporter::updateDestinationMeta() {
    const RemovableDrives::DriveInfo di = RemovableDrives::infoForPath(exportDir());
    m_destFreeBytes = di.rootPath.isEmpty() ? -1 : di.freeBytes;
    m_destIsRemovable = di.isRemovable;
    m_destFsType = di.fsType;
    m_destLabel = di.label;
}

void MusicMp3Exporter::addSavedFolder(const QString& dir) {
    if (!m_config) return;
    const QString clean = QDir::cleanPath(dir.trimmed());
    if (clean.isEmpty()) return;
    QStringList list = m_config->mp3SavedFolders();
    list.removeAll(clean);
    list.prepend(clean);
    m_config->setMp3SavedFolders(list);
    emit settingsChanged();
}

void MusicMp3Exporter::removeSavedFolder(const QString& dir) {
    if (!m_config) return;
    const QString clean = QDir::cleanPath(dir.trimmed());
    QStringList list = m_config->mp3SavedFolders();
    for (int i = list.size() - 1; i >= 0; --i) {
        if (QString::compare(list.at(i), clean, Qt::CaseInsensitive) == 0) {
            list.removeAt(i);
        }
    }
    m_config->setMp3SavedFolders(list);
    emit settingsChanged();
}

void MusicMp3Exporter::applyPreset(const QString& presetName) {
    if (!m_config) return;
    if (presetName.trimmed().toLower() == QStringLiteral("car_stereo")) {
        m_config->setMp3CarStereoMode(true);
        m_config->setMp3FolderLayout(QStringLiteral("flat"));
        m_config->setMp3PrefixTrackNumber(true);
        m_config->setMp3WriteM3u(true);
        m_config->setMp3Bitrate(192);
    } else {
        m_config->setMp3CarStereoMode(false);
        m_config->setMp3FolderLayout(QStringLiteral("collection"));
        m_config->setMp3PrefixTrackNumber(false);
        m_config->setMp3WriteM3u(false);
        m_config->setMp3Bitrate(320);
    }
    emit settingsChanged();
}

double MusicMp3Exporter::estimateBatchBytes(const QVariantList& tracks, int bitrateKbps) const {
    const int br = (bitrateKbps == 128 || bitrateKbps == 192 || bitrateKbps == 320) ? bitrateKbps : bitrate();
    const double bytesPerSec = (static_cast<double>(br) * 1000.0) / 8.0;
    double total = 0.0;
    for (const QVariant& v : tracks) {
        const QVariantMap m = v.toMap();
        double dur = m.value(QStringLiteral("duration_sec")).toDouble();
        if (dur <= 1.0) dur = m.value(QStringLiteral("duration")).toDouble();
        if (dur <= 1.0) dur = 210.0; // 3m30s fallback
        total += dur * bytesPerSec + (150.0 * 1024.0);
    }
    return total;
}

QString MusicMp3Exporter::buildOutputFileName(const QVariantMap& song, int trackNumber1Based,
                                              bool carStereoMode, bool prefixTrackNumber,
                                              int maxTrackNumberHint) {
    const QString title = song.value(QStringLiteral("name")).toString().trimmed().isEmpty()
                              ? song.value(QStringLiteral("title")).toString().trimmed()
                              : song.value(QStringLiteral("name")).toString().trimmed();
    const QString artist = song.value(QStringLiteral("artist")).toString().trimmed();
    QString stem;
    if (!artist.isEmpty() && !title.isEmpty()) {
        stem = QStringLiteral("%1 - %2").arg(artist, title);
    } else if (!title.isEmpty()) {
        stem = title;
    } else if (!artist.isEmpty()) {
        stem = artist;
    } else {
        stem = QStringLiteral("Track");
    }

    QString prefix;
    if (prefixTrackNumber && trackNumber1Based > 0) {
        prefix = SongDeduplicator::formatTrackNumber(trackNumber1Based, maxTrackNumberHint) + QStringLiteral(" - ");
    }

    if (carStereoMode) {
        const int maxStem = qMax(16, 60 - prefix.size()); // keep <= 64 chars incl. .mp3
        return prefix + Id3TagWriter::sanitizeFat32FileName(stem, true, maxStem) + QStringLiteral(".mp3");
    }
    const QString clean = DownloadManager::sanitizeFileName(stem);
    return prefix + (clean.isEmpty() ? QStringLiteral("Track") : clean) + QStringLiteral(".mp3");
}

QString MusicMp3Exporter::resolveCollisionFreePath(const QString& dir, const QString& fileName,
                                                   QSet<QString>& reservedLowerPaths, bool skipExisting) {
    const QFileInfo fi(fileName);
    const QString base = fi.completeBaseName();
    const QString ext = fi.suffix().isEmpty() ? QStringLiteral("mp3") : fi.suffix();

    const QString firstPath = QDir(dir).filePath(base + QLatin1Char('.') + ext);
    const QString firstKey = QDir::cleanPath(firstPath).toLower();
    if (skipExisting) {
        if (!reservedLowerPaths.contains(firstKey)) {
            reservedLowerPaths.insert(firstKey);
            return firstPath;
        }
    }

    for (int n = 1; n <= 999; ++n) {
        const QString candName = (n == 1)
                                     ? (base + QLatin1Char('.') + ext)
                                     : QStringLiteral("%1 (%2).%3").arg(base).arg(n).arg(ext);
        const QString candPath = QDir(dir).filePath(candName);
        const QString key = QDir::cleanPath(candPath).toLower();
        if (reservedLowerPaths.contains(key)) continue;
        if (!skipExisting && QFileInfo::exists(candPath)) continue;
        reservedLowerPaths.insert(key);
        return candPath;
    }
    return QDir(dir).filePath(base + QStringLiteral(" (dup).") + ext);
}

QByteArray MusicMp3Exporter::buildM3uContent(const QStringList& relativeFiles, bool asciiOnly) {
    QString out = QStringLiteral("#EXTM3U\n");
    for (const QString& rel : relativeFiles) {
        const QString line = rel.trimmed();
        if (line.isEmpty()) continue;
        out.append(asciiOnly ? Id3TagWriter::transliterateToAscii(line) : line);
        out.append(QLatin1Char('\n'));
    }
    return asciiOnly ? out.toLatin1() : out.toUtf8();
}

bool MusicMp3Exporter::transcodeAndTagToMp3(const QString& inputMediaPath,
                                            const QString& outputMp3Path,
                                            int bitrateKbps,
                                            bool carStereoMode,
                                            const Id3Metadata& meta,
                                            std::atomic<bool>* cancelFlag,
                                            QString* errorOut) {
    const MpvApiTable& mpv = loadMpvApi();
    if (!mpv.loaded || !mpv.create || !mpv.initialize || !mpv.terminate_destroy ||
        !mpv.set_option_string || !mpv.command_async || !mpv.wait_event) {
        if (errorOut) *errorOut = QStringLiteral("libmpv MP3 encoder unavailable: %1").arg(mpv.errorString);
        return false;
    }

    const int br = (bitrateKbps == 128 || bitrateKbps == 192 || bitrateKbps == 320) ? bitrateKbps : 320;
    QFile::remove(outputMp3Path);

    mpv_handle* ctx = mpv.create();
    if (!ctx) {
        if (errorOut) *errorOut = QStringLiteral("Failed creating libmpv encoder context");
        return false;
    }

    auto setOpt = [&](const char* k, const QByteArray& v) -> bool {
        const int rc = mpv.set_option_string(ctx, k, v.constData());
        if (rc < 0 && errorOut && errorOut->isEmpty()) {
            const char* es = mpv.error_string ? mpv.error_string(rc) : "error";
            *errorOut = QStringLiteral("libmpv option %1 failed: %2").arg(QString::fromLatin1(k), QString::fromUtf8(es));
        }
        return rc >= 0;
    };

    const QByteArray oacOpts = carStereoMode
                                   ? QByteArrayLiteral("b=") + QByteArray::number(br) + QByteArrayLiteral("k,compression_level=2")
                                   : QByteArrayLiteral("b=") + QByteArray::number(br) + QByteArrayLiteral("k");

    bool optsOk = setOpt("config", "no") &&
                  setOpt("vid", "no") &&
                  setOpt("ao", "null") &&
                  setOpt("oac", "libmp3lame") &&
                  setOpt("oacopts", oacOpts) &&
                  setOpt("of", "mp3") &&
                  setOpt("ofopts", carStereoMode ? "write_xing=0" : "") &&
                  setOpt("audio-channels", "stereo") &&
                  setOpt("o", outputMp3Path.toUtf8());

    if (optsOk && carStereoMode) {
        optsOk = setOpt("af", "aresample=44100");
    }

    if (!optsOk) {
        mpv.terminate_destroy(ctx);
        QFile::remove(outputMp3Path);
        return false;
    }

    const int initRc = mpv.initialize(ctx);
    if (initRc < 0) {
        const char* es = mpv.error_string ? mpv.error_string(initRc) : "init failed";
        if (errorOut) *errorOut = QStringLiteral("libmpv encoder init failed: %1").arg(QString::fromUtf8(es));
        mpv.terminate_destroy(ctx);
        QFile::remove(outputMp3Path);
        return false;
    }

    const QByteArray inputUtf8 = inputMediaPath.toUtf8();
    const char* cmd[] = {"loadfile", inputUtf8.constData(), nullptr};
    const int cmdRc = mpv.command_async(ctx, 1, cmd);
    if (cmdRc < 0) {
        if (errorOut) *errorOut = QStringLiteral("Failed starting MP3 encode");
        mpv.terminate_destroy(ctx);
        QFile::remove(outputMp3Path);
        return false;
    }

    bool finished = false;
    bool cancelled = false;
    int endErr = 0;
    for (int i = 0; i < 6000; ++i) { // up to ~15 min safety cap per song
        if (cancelFlag && cancelFlag->load()) {
            cancelled = true;
            const char* stopCmd[] = {"quit", nullptr};
            mpv.command_async(ctx, 2, stopCmd);
            break;
        }
        mpv_event* ev = mpv.wait_event(ctx, 0.15);
        if (!ev) continue;
        if (ev->event_id == MPV_EVENT_END_FILE) {
            const auto* ef = static_cast<const mpv_event_end_file*>(ev->data);
            endErr = ef ? ef->error : ev->error;
            if (ef && ef->reason == MPV_END_FILE_REASON_ERROR && endErr == 0) {
                endErr = MPV_ERROR_GENERIC;
            }
            finished = true;
            break;
        }
        if (ev->event_id == MPV_EVENT_SHUTDOWN) {
            break;
        }
    }

    mpv.terminate_destroy(ctx);

    if (cancelled) {
        QFile::remove(outputMp3Path);
        if (errorOut) *errorOut = QStringLiteral("Cancelled");
        return false;
    }
    if (!finished || endErr < 0) {
        QFile::remove(outputMp3Path);
        if (errorOut) {
            const char* es = (mpv.error_string && endErr < 0) ? mpv.error_string(endErr) : "encode did not finish";
            *errorOut = QStringLiteral("MP3 encode failed: %1").arg(QString::fromUtf8(es));
        }
        return false;
    }
    const QFileInfo fi(outputMp3Path);
    if (!fi.exists() || fi.size() < 256) {
        QFile::remove(outputMp3Path);
        if (errorOut) *errorOut = QStringLiteral("Encoded MP3 file is empty");
        return false;
    }

    QString tagErr;
    if (!Id3TagWriter::rewriteFileWithTag(outputMp3Path, meta, &tagErr)) {
        QFile::remove(outputMp3Path);
        if (errorOut) *errorOut = tagErr;
        return false;
    }
    return true;
}

QVariantMap MusicMp3Exporter::analyzeBatchForFolder(const QVariantList& tracks,
                                                     const QString& collectionName,
                                                     const QString& destDirOverride,
                                                     const QString& folderLayoutOverride,
                                                     bool continueNum) const {
    const QString baseDest = QDir::cleanPath(destDirOverride.trimmed().isEmpty() ? exportDir() : destDirOverride.trimmed());
    const QString layout = folderLayoutOverride.trimmed().isEmpty() ? folderLayout() : folderLayoutOverride.trimmed();
    QString targetDir = baseDest;
    const QString trimmedColl = collectionName.trimmed();
    if (layout != QStringLiteral("flat") && !trimmedColl.isEmpty() && tracks.size() > 1) {
        const QString sub = carStereoMode()
                                ? Id3TagWriter::sanitizeFat32FileName(trimmedColl, true, 48)
                                : DownloadManager::sanitizeFileName(trimmedColl);
        if (!sub.isEmpty()) targetDir = QDir(baseDest).filePath(sub);
    }

    const FolderIndex fIdx = SongDeduplicator::loadFolderIndex(targetDir);
    QSet<int> batchDropped;
    const QVariantList deduped = SongDeduplicator::dedupeTrackList(tracks, &batchDropped);

    int alreadyInFolder = 0;
    for (const QVariant& v : deduped) {
        const SongFingerprint fp = SongDeduplicator::computeFingerprint(v.toMap());
        if (SongDeduplicator::matchesAny(fp, fIdx.entries)) {
            ++alreadyInFolder;
        }
    }

    QVariantMap out;
    out.insert(QStringLiteral("unique_count"), qMax(0, deduped.size() - alreadyInFolder));
    out.insert(QStringLiteral("batch_duplicates"), batchDropped.size());
    out.insert(QStringLiteral("already_in_folder"), alreadyInFolder);
    out.insert(QStringLiteral("next_start_number"), continueNum ? fIdx.nextTrackNumber() : 1);
    return out;
}

int MusicMp3Exporter::enqueueBatch(const QVariantList& tracks, const QString& collectionName,
                                   const QVariantMap& overrides) {
    return enqueueBatchDetailed(tracks, collectionName, overrides).value(QStringLiteral("total")).toInt();
}

QVariantMap MusicMp3Exporter::enqueueBatchDetailed(const QVariantList& tracks,
                                                   const QString& collectionName,
                                                   const QVariantMap& overrides) {
    QVariantMap summary;
    summary.insert(QStringLiteral("total"), 0);
    summary.insert(QStringLiteral("queued"), 0);
    summary.insert(QStringLiteral("skipped_duplicates"), 0);
    summary.insert(QStringLiteral("skipped_existing"), 0);
    QVariantMap jobMap;
    if (tracks.isEmpty()) return summary;

    const QString rawDest = overrides.contains(QStringLiteral("destDir"))
                                ? overrides.value(QStringLiteral("destDir")).toString()
                                : exportDir();
    const QString baseDest = QDir::cleanPath(rawDest.trimmed());
    if (baseDest.isEmpty()) {
        emit toastRequested(QStringLiteral("Choose an MP3 export folder first"));
        return summary;
    }

    if (!RemovableDrives::isPathWritableNow(baseDest)) {
        emit toastRequested(QStringLiteral("Selected folder/drive is unavailable or read-only"));
        return summary;
    }

    const int br = overrides.contains(QStringLiteral("bitrate"))
                       ? overrides.value(QStringLiteral("bitrate")).toInt()
                       : bitrate();
    const int validBr = (br == 128 || br == 192 || br == 320) ? br : 320;
    const bool optEmbedArt = overrides.contains(QStringLiteral("embedArt"))
                                 ? overrides.value(QStringLiteral("embedArt")).toBool()
                                 : embedArt();
    const bool optStereo = overrides.contains(QStringLiteral("carStereoMode"))
                               ? overrides.value(QStringLiteral("carStereoMode")).toBool()
                               : carStereoMode();
    const QString optLayout = overrides.contains(QStringLiteral("folderLayout"))
                                  ? overrides.value(QStringLiteral("folderLayout")).toString()
                                  : folderLayout();
    const bool optPrefix = overrides.contains(QStringLiteral("prefixTrackNumber"))
                               ? overrides.value(QStringLiteral("prefixTrackNumber")).toBool()
                               : prefixTrackNumber();
    const bool optM3u = overrides.contains(QStringLiteral("writeM3uPlaylist"))
                            ? overrides.value(QStringLiteral("writeM3uPlaylist")).toBool()
                            : writeM3uPlaylist();
    const bool optSkip = overrides.contains(QStringLiteral("skipExisting"))
                             ? overrides.value(QStringLiteral("skipExisting")).toBool()
                             : skipExisting();
    const bool optSkipDup = overrides.contains(QStringLiteral("skipDuplicates"))
                                ? overrides.value(QStringLiteral("skipDuplicates")).toBool()
                                : skipDuplicates();
    const bool optContinueNum = overrides.contains(QStringLiteral("continueNumbering"))
                                    ? overrides.value(QStringLiteral("continueNumbering")).toBool()
                                    : continueNumbering();

    // Persist chosen settings & remember destination folder
    if (m_config) {
        m_config->setMp3ExportDir(baseDest);
        m_config->setMp3Bitrate(validBr);
        m_config->setMp3EmbedArt(optEmbedArt);
        m_config->setMp3CarStereoMode(optStereo);
        m_config->setMp3FolderLayout(optLayout);
        m_config->setMp3PrefixTrackNumber(optPrefix);
        m_config->setMp3WriteM3u(optM3u);
        m_config->setMp3SkipExisting(optSkip);
        m_config->setMp3SkipDuplicates(optSkipDup);
        m_config->setMp3ContinueNumbering(optContinueNum);
        addSavedFolder(baseDest);
    }
    updateDestinationMeta();
    emit settingsChanged();
    emit drivesChanged();

    const double estBytes = estimateBatchBytes(tracks, validBr);
    const qint64 freeBytes = RemovableDrives::freeBytesForPath(baseDest);
    if (freeBytes >= 0 && estBytes * 1.08 > static_cast<double>(freeBytes)) {
        emit toastRequested(QStringLiteral("Not enough free space at destination drive"));
        return summary;
    }

    QString targetDir = baseDest;
    const QString trimmedColl = collectionName.trimmed();
    if (optLayout != QStringLiteral("flat") && !trimmedColl.isEmpty() && tracks.size() > 1) {
        const QString sub = optStereo
                                ? Id3TagWriter::sanitizeFat32FileName(trimmedColl, true, 48)
                                : DownloadManager::sanitizeFileName(trimmedColl);
        if (!sub.isEmpty()) {
            targetDir = QDir(baseDest).filePath(sub);
        }
    }

    const FolderIndex folderIdx = SongDeduplicator::loadFolderIndex(targetDir);
    QSet<int> batchDropped;
    if (optSkipDup) {
        SongDeduplicator::dedupeTrackList(tracks, &batchDropped);
    }
    // Also dedupe against already-queued non-terminal jobs targeting the same folder
    QList<SongFingerprint> activeFolderFps;
    if (optSkipDup) {
        for (const ExportJob& ej : m_jobs) {
            if (!isTerminalStage(ej.stage) && QString::compare(ej.destDir, targetDir, Qt::CaseInsensitive) == 0) {
                activeFolderFps.append(SongDeduplicator::computeFingerprint(ej.song));
            }
        }
    }

    const int startNumber = optContinueNum ? folderIdx.nextTrackNumber() : 1;
    const int maxExpectedNum = startNumber + tracks.size();
    int nextAssignedNum = startNumber;

    const QString batchId = QStringLiteral("batch_%1").arg(m_nextBatchSeq++);
    BatchTracker tracker;
    tracker.collectionName = trimmedColl.isEmpty() ? QStringLiteral("AuroraPlay_Playlist") : trimmedColl;
    tracker.destDir = targetDir;
    tracker.writeM3u = optM3u && tracks.size() > 1;
    tracker.carStereoMode = optStereo;
    tracker.destIsRemovable = RemovableDrives::infoForPath(baseDest).isRemovable;

    QDir().mkpath(tempWorkDir());

    QList<ExportJob> newJobs;
    newJobs.reserve(tracks.size());
    int skippedImmediate = 0;
    int skippedDuplicates = 0;

    for (int i = 0; i < tracks.size(); ++i) {
        const QVariantMap song = tracks.at(i).toMap();
        if (song.isEmpty()) continue;

        const QString title = song.value(QStringLiteral("name")).toString().trimmed().isEmpty()
                                  ? song.value(QStringLiteral("title")).toString().trimmed()
                                  : song.value(QStringLiteral("name")).toString().trimmed();
        if (title.isEmpty() && song.value(QStringLiteral("id")).toString().isEmpty()) continue;

        const SongFingerprint fp = SongDeduplicator::computeFingerprint(song);
        QString matchedExistingFile;
        const bool isBatchDup = optSkipDup && batchDropped.contains(i);
        const bool isActiveDup = optSkipDup && SongDeduplicator::matchesAny(fp, activeFolderFps);
        const bool isFolderDup = optSkipDup && SongDeduplicator::matchesAny(fp, folderIdx.entries, &matchedExistingFile);

        ExportJob j;
        j.jobId = QStringLiteral("mp3_%1").arg(m_nextJobSeq++);
        j.batchId = batchId;
        j.songId = song.value(QStringLiteral("id")).toString();
        j.song = song;
        j.title = title.isEmpty() ? QStringLiteral("Untitled") : title;
        j.artist = song.value(QStringLiteral("artist")).toString().trimmed();
        j.album = song.value(QStringLiteral("album_name")).toString().trimmed();
        if (j.album.isEmpty()) j.album = song.value(QStringLiteral("album")).toString().trimmed();
        j.year = extractYearString(song);
        j.coverUrl = extractCoverUrl(song);
        j.destDir = targetDir;
        j.bitrate = validBr;
        j.embedArt = optEmbedArt;
        j.carStereoMode = optStereo;
        j.skipExisting = optSkip;
        j.skipDuplicates = optSkipDup;
        j.destIsRemovable = tracker.destIsRemovable;

        if (!j.songId.isEmpty()) {
            jobMap.insert(j.songId, j.jobId);
        }

        if (isBatchDup || isActiveDup) {
            j.trackNumber = 0;
            j.stage = QStringLiteral("Duplicate");
            j.progress = 1.0;
            j.error = QStringLiteral("Duplicate in batch (skipped)");
            ++skippedDuplicates;
            ++tracker.skipped;
        } else if (isFolderDup) {
            j.trackNumber = 0;
            j.outputPath = QDir(targetDir).filePath(matchedExistingFile);
            j.relativeName = matchedExistingFile;
            j.stage = QStringLiteral("Skipped");
            j.progress = 1.0;
            j.error = QStringLiteral("Already in folder");
            ++skippedImmediate;
            ++tracker.skipped;
        } else {
            j.assignedNumber = nextAssignedNum;
            j.trackNumber = nextAssignedNum;
            j.relativeName = buildOutputFileName(song, j.assignedNumber, optStereo, optPrefix, maxExpectedNum);
            j.outputPath = resolveCollisionFreePath(targetDir, j.relativeName, m_reservedDestPaths, optSkip);
            j.relativeName = QFileInfo(j.outputPath).fileName();
            j.tempMediaPath = QDir(tempWorkDir()).filePath(j.jobId + QStringLiteral(".m4a"));
            j.tempMp3Path = QDir(tempWorkDir()).filePath(j.jobId + QStringLiteral(".mp3"));
            if (m_resolver) {
                j.candidateUrls = m_resolver(song);
            }
            if (optSkip) {
                const QFileInfo existing(j.outputPath);
                if (existing.exists() && existing.size() > kMinValidAudioBytes) {
                    j.stage = QStringLiteral("Skipped");
                    j.progress = 1.0;
                    ++skippedImmediate;
                    ++tracker.skipped;
                }
            }
            if (j.stage == QStringLiteral("Queued")) {
                ++nextAssignedNum;
                if (optSkipDup) activeFolderFps.append(fp);
            }
        }
        ++tracker.total;
        tracker.jobIdsOrder.append(j.jobId);
        newJobs.append(std::move(j));
    }

    if (newJobs.isEmpty()) return summary;

    const int startRow = m_jobs.size();
    beginInsertRows(QModelIndex(), startRow, startRow + newJobs.size() - 1);
    for (ExportJob& j : newJobs) {
        m_jobs.append(std::move(j));
    }
    endInsertRows();

    m_batches.insert(batchId, tracker);
    const int queuedCount = tracker.total - skippedImmediate - skippedDuplicates;
    if (queuedCount > 0) {
        QString msg = QStringLiteral("Queued %1 MP3%2 (%3 kbps)").arg(queuedCount).arg(queuedCount == 1 ? "" : "s").arg(validBr);
        if (optPrefix && optContinueNum && startNumber > 1) {
            msg += QStringLiteral(" \u2022 #%1+").arg(SongDeduplicator::formatTrackNumber(startNumber, maxExpectedNum));
        }
        if (skippedDuplicates > 0 || skippedImmediate > 0) {
            msg += QStringLiteral(" (%1 skipped)").arg(skippedDuplicates + skippedImmediate);
        }
        emit toastRequested(msg);
    } else {
        emit toastRequested(QStringLiteral("All %1 tracks skipped (already saved or duplicates)").arg(skippedImmediate + skippedDuplicates));
    }
    emit summaryChanged();
    pumpQueue();
    finalizeBatchIfComplete(batchId);

    summary.insert(QStringLiteral("total"), newJobs.size());
    summary.insert(QStringLiteral("queued"), queuedCount);
    summary.insert(QStringLiteral("skipped_duplicates"), skippedDuplicates);
    summary.insert(QStringLiteral("skipped_existing"), skippedImmediate);
    summary.insert(QStringLiteral("job_map"), jobMap);
    return summary;
}

int MusicMp3Exporter::indexOfJob(const QString& jobId) const {
    for (int i = 0; i < m_jobs.size(); ++i) {
        if (m_jobs.at(i).jobId == jobId) return i;
    }
    return -1;
}

void MusicMp3Exporter::emitRowChanged(int row) {
    if (row < 0 || row >= m_jobs.size()) return;
    const QModelIndex idx = index(row, 0);
    emit dataChanged(idx, idx);
    const ExportJob& j = m_jobs.at(row);
    emit jobUpdated(j.jobId, j.stage, j.progress, j.outputPath, j.error);
}

void MusicMp3Exporter::cleanupJobTemps(ExportJob& job) {
    if (job.tempMediaFile) {
        job.tempMediaFile->close();
        delete job.tempMediaFile;
        job.tempMediaFile = nullptr;
    }
    if (!job.reusingLocalInput && !job.tempMediaPath.isEmpty()) {
        QFile::remove(job.tempMediaPath);
    }
    if (!job.tempMp3Path.isEmpty()) {
        QFile::remove(job.tempMp3Path);
        QFile::remove(job.tempMp3Path + QStringLiteral(".tagtmp"));
    }
}

void MusicMp3Exporter::pumpQueue() {
    int curDownloads = 0;
    int curEncodes = 0;
    for (const ExportJob& j : m_jobs) {
        if (isDownloadingStage(j.stage)) ++curDownloads;
        if (isEncodingStage(j.stage)) ++curEncodes;
    }

    for (int i = 0; i < m_jobs.size() && curDownloads < kMaxConcurrentDownloads; ++i) {
        if (m_jobs.at(i).stage != QStringLiteral("Queued")) continue;
        // Prefer local offline .m4a directly if already cached
        const QStringList cands = m_jobs.at(i).candidateUrls;
        if (!cands.isEmpty() && QFileInfo::exists(cands.first()) && QFileInfo(cands.first()).size() > kMinValidAudioBytes) {
            if (curEncodes < kMaxConcurrentEncodes) {
                m_jobs[i].reusingLocalInput = true;
                m_jobs[i].tempMediaPath = cands.first();
                m_jobs[i].stage = QStringLiteral("Converting");
                m_jobs[i].progress = 0.50;
                emitRowChanged(i);
                startCoverFetchIfNeeded(i);
                startEncodeWorker(i);
                ++curEncodes;
            }
            continue;
        }
        startDownloadForJob(i);
        ++curDownloads;
    }
    emit summaryChanged();
}

void MusicMp3Exporter::startCoverFetchIfNeeded(int idx) {
    if (idx < 0 || idx >= m_jobs.size() || !m_api) return;
    ExportJob& job = m_jobs[idx];
    if (!job.embedArt || job.coverUrl.isEmpty() || !job.coverBytes.isEmpty() || job.coverReply) return;

    const QString jid = job.jobId;
    QNetworkReply* reply = m_api->getMusicFile(job.coverUrl);
    if (!reply) return;
    job.coverReply = reply;
    connect(reply, &QNetworkReply::finished, this, [this, reply, jid]() {
        const QByteArray data = (reply->error() == QNetworkReply::NoError && reply->isOpen() && reply->isReadable())
                                    ? reply->readAll()
                                    : QByteArray();
        reply->deleteLater();
        const int i = indexOfJob(jid);
        if (i < 0) return;
        m_jobs[i].coverReply = nullptr;
        if (data.size() > 256) {
            m_jobs[i].coverBytes = data;
        }
        // If audio download already finished waiting only for cover, kick encode now
        if (m_jobs[i].stage == QStringLiteral("Preparing")) {
            startEncodeWorker(i);
        }
    });
}

void MusicMp3Exporter::startDownloadForJob(int idx) {
    if (idx < 0 || idx >= m_jobs.size()) return;
    ExportJob& job = m_jobs[idx];
    if (job.cancelFlag->load()) {
        markJobFinished(job.jobId, QStringLiteral("Cancelled"), QStringLiteral("Cancelled"));
        return;
    }
    if (!m_api) {
        markJobFinished(job.jobId, QStringLiteral("Failed"), QStringLiteral("Network client unavailable"));
        return;
    }

    QString url;
    while (job.candidateIdx < job.candidateUrls.size()) {
        const QString c = job.candidateUrls.at(job.candidateIdx++).trimmed();
        if (c.startsWith(QStringLiteral("http"), Qt::CaseInsensitive)) {
            url = c;
            break;
        }
    }
    if (url.isEmpty()) {
        markJobFinished(job.jobId, QStringLiteral("Failed"), QStringLiteral("No downloadable audio URL found"));
        return;
    }

    QDir().mkpath(tempWorkDir());
    QFile::remove(job.tempMediaPath);
    job.tempMediaFile = new QFile(job.tempMediaPath);
    if (!job.tempMediaFile->open(QIODevice::WriteOnly | QIODevice::Truncate)) {
        delete job.tempMediaFile;
        job.tempMediaFile = nullptr;
        markJobFinished(job.jobId, QStringLiteral("Failed"), QStringLiteral("Cannot create local temp file"));
        return;
    }

    job.stage = QStringLiteral("Downloading");
    job.progress = 0.02;
    job.error.clear();
    emitRowChanged(idx);
    startCoverFetchIfNeeded(idx);

    const QString jid = job.jobId;
    QNetworkReply* reply = m_api->getMusicFile(url);
    if (!reply) {
        finishDownloadAttempt(jid, false, QStringLiteral("Failed starting audio download"));
        return;
    }
    job.activeReply = reply;

    connect(reply, &QNetworkReply::readyRead, this, [this, reply, jid]() {
        const int i = indexOfJob(jid);
        if (i < 0 || !m_jobs[i].tempMediaFile || m_jobs[i].cancelFlag->load()) return;
        const QByteArray chunk = reply->readAll();
        if (!chunk.isEmpty()) {
            m_jobs[i].tempMediaFile->write(chunk);
        }
    });

    connect(reply, &QNetworkReply::downloadProgress, this, [this, jid](qint64 got, qint64 total) {
        const int i = indexOfJob(jid);
        if (i < 0 || m_jobs[i].stage != QStringLiteral("Downloading")) return;
        if (total > 0) {
            m_jobs[i].progress = qBound(0.02, 0.54 * (static_cast<double>(got) / static_cast<double>(total)), 0.54);
            emitRowChanged(i);
            emit summaryChanged();
        }
    });

    connect(reply, &QNetworkReply::finished, this, [this, reply, jid]() {
        const int status = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
        const QByteArray tail = (reply->isOpen() && reply->isReadable()) ? reply->readAll() : QByteArray();
        const auto netErr = reply->error();
        const QString errStr = reply->errorString();
        reply->deleteLater();

        const int i = indexOfJob(jid);
        if (i < 0) return;
        m_jobs[i].activeReply = nullptr;
        if (m_jobs[i].tempMediaFile && !tail.isEmpty()) {
            m_jobs[i].tempMediaFile->write(tail);
        }
        qint64 written = 0;
        if (m_jobs[i].tempMediaFile) {
            m_jobs[i].tempMediaFile->flush();
            written = m_jobs[i].tempMediaFile->size();
            m_jobs[i].tempMediaFile->close();
            delete m_jobs[i].tempMediaFile;
            m_jobs[i].tempMediaFile = nullptr;
        }
        const bool ok = (netErr == QNetworkReply::NoError) && status >= 200 && status < 300 && written > kMinValidAudioBytes;
        finishDownloadAttempt(jid, ok, ok ? QString() : (errStr.isEmpty() ? QStringLiteral("HTTP %1").arg(status) : errStr));
    });
}

void MusicMp3Exporter::finishDownloadAttempt(const QString& jobId, bool ok, const QString& errMsg) {
    const int idx = indexOfJob(jobId);
    if (idx < 0) return;
    ExportJob& job = m_jobs[idx];

    if (job.cancelFlag->load()) {
        markJobFinished(jobId, QStringLiteral("Cancelled"), QStringLiteral("Cancelled"));
        return;
    }

    if (!ok) {
        QFile::remove(job.tempMediaPath);
        if (job.candidateIdx < job.candidateUrls.size()) {
            startDownloadForJob(idx);
            return;
        }
        markJobFinished(jobId, QStringLiteral("Failed"), errMsg);
        return;
    }

    // Wait briefly for in-flight cover art fetch if still running (up to next finished signal)
    if (job.coverReply && job.coverReply->isRunning()) {
        job.stage = QStringLiteral("Preparing");
        job.progress = 0.56;
        emitRowChanged(idx);
        pumpQueue();
        return;
    }

    startEncodeWorker(idx);
}

void MusicMp3Exporter::startEncodeWorker(int idx) {
    if (idx < 0 || idx >= m_jobs.size()) return;
    ExportJob& job = m_jobs[idx];
    if (job.cancelFlag->load()) {
        markJobFinished(job.jobId, QStringLiteral("Cancelled"), QStringLiteral("Cancelled"));
        return;
    }

    job.stage = QStringLiteral("Converting");
    job.progress = 0.58;
    emitRowChanged(idx);
    emit summaryChanged();

    const QString jid = job.jobId;
    const QString inPath = job.tempMediaPath;
    const QString outTmpMp3 = job.tempMp3Path;
    const QString destPath = job.outputPath;
    const QString destDir = job.destDir;
    const int br = job.bitrate;
    const bool stereo = job.carStereoMode;
    auto cancelFlag = job.cancelFlag;

    Id3Metadata meta;
    meta.title = job.title;
    meta.artist = job.artist;
    meta.album = job.album;
    meta.year = job.year;
    meta.trackNumber = job.trackNumber;
    meta.coverBytes = job.coverBytes;
    meta.carStereoMode = job.carStereoMode;
    meta.embedArt = job.embedArt;

    const int assignedNum = job.assignedNumber;
    const QString relName = job.relativeName;
    const QVariantMap songSnap = job.song;

    QPointer<MusicMp3Exporter> self(this);
    m_encodePool.start([self, jid, inPath, outTmpMp3, destPath, destDir, br, stereo, meta, assignedNum, relName, songSnap, cancelFlag]() {
        QString err;
        if (!transcodeAndTagToMp3(inPath, outTmpMp3, br, stereo, meta, cancelFlag.get(), &err)) {
            const bool cancelled = cancelFlag->load() || err == QStringLiteral("Cancelled");
            QMetaObject::invokeMethod(self.data(), [self, jid, cancelled, err]() {
                if (!self) return;
                self->markJobFinished(jid, cancelled ? QStringLiteral("Cancelled") : QStringLiteral("Failed"), err);
            }, Qt::QueuedConnection);
            return;
        }

        if (cancelFlag->load()) {
            QFile::remove(outTmpMp3);
            QMetaObject::invokeMethod(self.data(), [self, jid]() {
                if (!self) return;
                self->markJobFinished(jid, QStringLiteral("Cancelled"), QStringLiteral("Cancelled"));
            }, Qt::QueuedConnection);
            return;
        }

        QMetaObject::invokeMethod(self.data(), [self, jid]() {
            if (!self) return;
            const int i = self->indexOfJob(jid);
            if (i < 0) return;
            self->m_jobs[i].stage = QStringLiteral("Copying");
            self->m_jobs[i].progress = 0.92;
            self->emitRowChanged(i);
            self->emit summaryChanged();
        }, Qt::QueuedConnection);

        if (!RemovableDrives::isPathWritableNow(destDir)) {
            QFile::remove(outTmpMp3);
            QMetaObject::invokeMethod(self.data(), [self, jid]() {
                if (!self) return;
                self->markJobFinished(jid, QStringLiteral("Failed"),
                                      QStringLiteral("Destination drive disconnected or read-only"));
            }, Qt::QueuedConnection);
            return;
        }

        // Serialize destination writes to protect USB/FAT32 flash throughput
        auto copyMu = self ? self->m_copyMutex : nullptr;
        bool copied = false;
        if (copyMu) {
            QMutexLocker lk(copyMu.get());
            copied = RemovableDrives::safeCopyAndFlush(outTmpMp3, destPath, &err);
            if (copied) {
                FolderIndex fi = SongDeduplicator::loadFolderIndex(destDir);
                SongDeduplicator::recordExportedSong(fi, relName, assignedNum, songSnap);
                SongDeduplicator::saveFolderIndex(destDir, fi, nullptr);
            }
        } else {
            copied = RemovableDrives::safeCopyAndFlush(outTmpMp3, destPath, &err);
        }
        QFile::remove(outTmpMp3);

        QMetaObject::invokeMethod(self.data(), [self, jid, copied, err]() {
            if (!self) return;
            self->markJobFinished(jid, copied ? QStringLiteral("Done") : QStringLiteral("Failed"),
                                  copied ? QString() : err);
        }, Qt::QueuedConnection);
    });

    pumpQueue();
}

void MusicMp3Exporter::markJobFinished(const QString& jobId, const QString& stage, const QString& errMsg) {
    const int idx = indexOfJob(jobId);
    if (idx < 0) return;
    ExportJob& job = m_jobs[idx];
    if (isTerminalStage(job.stage)) return;

    if (job.activeReply) {
        job.activeReply->abort();
        job.activeReply->deleteLater();
        job.activeReply = nullptr;
    }
    if (job.coverReply) {
        job.coverReply->abort();
        job.coverReply->deleteLater();
        job.coverReply = nullptr;
    }
    cleanupJobTemps(job);

    job.stage = stage;
    job.error = errMsg;
    job.progress = (stage == QStringLiteral("Done") || stage == QStringLiteral("Skipped")) ? 1.0 : job.progress;

    if (m_batches.contains(job.batchId)) {
        BatchTracker& bt = m_batches[job.batchId];
        if (stage == QStringLiteral("Done")) ++bt.done;
        else if (stage == QStringLiteral("Skipped")) ++bt.skipped;
        else if (stage == QStringLiteral("Cancelled")) ++bt.cancelled;
        else ++bt.failed;
    }

    emitRowChanged(idx);
    updateDestinationMeta();
    emit drivesChanged();
    emit summaryChanged();
    finalizeBatchIfComplete(job.batchId);
    pumpQueue();
}

void MusicMp3Exporter::finalizeBatchIfComplete(const QString& batchId) {
    if (!m_batches.contains(batchId)) return;
    const BatchTracker bt = m_batches.value(batchId);
    const int finished = bt.done + bt.failed + bt.skipped + bt.cancelled;
    if (finished < bt.total) return;

    // Optional .m3u playlist written once all tracks in the collection finish
    if (bt.writeM3u && (bt.done + bt.skipped) > 0) {
        QStringList rels;
        for (const QString& jid : bt.jobIdsOrder) {
            const int i = indexOfJob(jid);
            if (i < 0) continue;
            const ExportJob& j = m_jobs.at(i);
            if (j.stage == QStringLiteral("Done") || j.stage == QStringLiteral("Skipped")) {
                rels.append(j.relativeName);
            }
        }
        if (!rels.isEmpty()) {
            const QString m3uBase = bt.carStereoMode
                                        ? Id3TagWriter::sanitizeFat32FileName(bt.collectionName, true, 48)
                                        : DownloadManager::sanitizeFileName(bt.collectionName);
            const QString m3uPath = QDir(bt.destDir).filePath(
                (m3uBase.isEmpty() ? QStringLiteral("Playlist") : m3uBase) + QStringLiteral(".m3u"));
            SongDeduplicator::appendM3uUnique(m3uPath, rels, bt.carStereoMode, nullptr);
        }
    }

    m_batches.remove(batchId);
    if (bt.done > 0 || bt.failed > 0) {
        QString msg;
        if (bt.failed > 0) {
            msg = QStringLiteral("MP3 export finished: %1 saved, %2 failed").arg(bt.done).arg(bt.failed);
        } else if (bt.destIsRemovable) {
            msg = QStringLiteral("Saved %1 MP3%2 to USB — safe to eject")
                      .arg(bt.done).arg(bt.done == 1 ? "" : "s");
        } else {
            msg = QStringLiteral("Saved %1 MP3%2").arg(bt.done).arg(bt.done == 1 ? "" : "s");
        }
        emit toastRequested(msg);
    }
    emit batchCompleted(bt.done, bt.failed, bt.skipped, bt.destIsRemovable);
}

void MusicMp3Exporter::cancelItem(const QString& jobId) {
    const int idx = indexOfJob(jobId);
    if (idx < 0) return;
    ExportJob& job = m_jobs[idx];
    if (isTerminalStage(job.stage)) return;
    job.cancelFlag->store(true);
    if (job.stage == QStringLiteral("Queued") || job.stage == QStringLiteral("Preparing") ||
        job.stage == QStringLiteral("Downloading")) {
        markJobFinished(jobId, QStringLiteral("Cancelled"), QStringLiteral("Cancelled"));
    }
}

void MusicMp3Exporter::cancelAll() {
    for (int i = 0; i < m_jobs.size(); ++i) {
        if (!isTerminalStage(m_jobs.at(i).stage)) {
            cancelItem(m_jobs.at(i).jobId);
        }
    }
}

void MusicMp3Exporter::retryFailed() {
    int retried = 0;
    for (int i = 0; i < m_jobs.size(); ++i) {
        if (m_jobs.at(i).stage == QStringLiteral("Failed") ||
            m_jobs.at(i).stage == QStringLiteral("Cancelled")) {
            ExportJob& j = m_jobs[i];
            j.cancelFlag = std::make_shared<std::atomic<bool>>(false);
            j.reusingLocalInput = false;
            j.tempMediaPath = QDir(tempWorkDir()).filePath(j.jobId + QStringLiteral(".m4a"));
            j.tempMp3Path = QDir(tempWorkDir()).filePath(j.jobId + QStringLiteral(".mp3"));
            j.stage = QStringLiteral("Queued");
            j.progress = 0.0;
            j.error.clear();
            j.candidateIdx = 0;
            emitRowChanged(i);
            ++retried;
        }
    }
    if (retried > 0) {
        emit summaryChanged();
        pumpQueue();
    }
}

void MusicMp3Exporter::clearCompleted() {
    for (int i = m_jobs.size() - 1; i >= 0; --i) {
        if (isTerminalStage(m_jobs.at(i).stage)) {
            const QString key = QDir::cleanPath(m_jobs.at(i).outputPath).toLower();
            m_reservedDestPaths.remove(key);
            beginRemoveRows(QModelIndex(), i, i);
            m_jobs.removeAt(i);
            endRemoveRows();
        }
    }
    emit summaryChanged();
}

void MusicMp3Exporter::openExportFolder() const {
    const QString d = exportDir();
    if (d.isEmpty()) return;
    QDir().mkpath(d);
    QDesktopServices::openUrl(QUrl::fromLocalFile(d));
}

void MusicMp3Exporter::revealFile(const QString& filePath) const {
    if (filePath.isEmpty()) return;
#ifdef Q_OS_WIN
    if (QFileInfo::exists(filePath)) {
        const QString native = QDir::toNativeSeparators(filePath);
        QProcess::startDetached(QStringLiteral("explorer.exe"),
                                {QStringLiteral("/select,"), native});
        return;
    }
#endif
    const QString dir = QFileInfo(filePath).absolutePath();
    if (!dir.isEmpty()) {
        QDesktopServices::openUrl(QUrl::fromLocalFile(dir));
    }
}

void MusicMp3Exporter::openFile(const QString& filePath) const {
    if (filePath.isEmpty() || !QFileInfo::exists(filePath)) return;
    QDesktopServices::openUrl(QUrl::fromLocalFile(filePath));
}
