#include "core/SongDeduplicator.hpp"

#include "core/Id3TagWriter.hpp"
#include "core/RemovableDrives.hpp"

#include <QDateTime>
#include <QDir>
#include <QFile>
#include <QFileInfo>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QRegularExpression>
#include <QtEndian>
#include <algorithm>
#include <cstring>

namespace {

QString normalizeSpacesAndPunct(QString s) {
    s = Id3TagWriter::transliterateToAscii(s).toLower();
    static const QRegularExpression kNonAlnum(QStringLiteral("[^a-z0-9]+"));
    s.replace(kNonAlnum, QStringLiteral(" "));
    return s.trimmed();
}

quint32 decodeSyncsafe(const unsigned char* p) {
    return (static_cast<quint32>(p[0] & 0x7Fu) << 21) |
           (static_cast<quint32>(p[1] & 0x7Fu) << 14) |
           (static_cast<quint32>(p[2] & 0x7Fu) << 7) |
           static_cast<quint32>(p[3] & 0x7Fu);
}

QString decodeId3Text(const QByteArray& payload) {
    if (payload.isEmpty()) return {};
    const unsigned char enc = static_cast<unsigned char>(payload[0]);
    const QByteArray body = payload.mid(1);
    if (body.isEmpty()) return {};

    QString out;
    if (enc == 0x00) {
        out = QString::fromLatin1(body);
    } else if (enc == 0x03) {
        out = QString::fromUtf8(body);
    } else if (enc == 0x01 || enc == 0x02) {
        const auto* u = reinterpret_cast<const unsigned char*>(body.constData());
        int start = 0;
        bool bigEndian = (enc == 0x02);
        if (enc == 0x01 && body.size() >= 2) {
            if (u[0] == 0xFF && u[1] == 0xFE) {
                bigEndian = false;
                start = 2;
            } else if (u[0] == 0xFE && u[1] == 0xFF) {
                bigEndian = true;
                start = 2;
            }
        }
        const int rem = body.size() - start;
        const int count = rem / 2;
        out.reserve(count);
        for (int i = 0; i < count; ++i) {
            const uchar b0 = u[start + i * 2];
            const uchar b1 = u[start + i * 2 + 1];
            const ushort ch = bigEndian ? static_cast<ushort>((b0 << 8) | b1)
                                        : static_cast<ushort>(b0 | (b1 << 8));
            if (ch == 0) break;
            out.append(QChar(ch));
        }
    }
    const int nulIdx = out.indexOf(QChar('\0'));
    if (nulIdx >= 0) out = out.left(nulIdx);
    return out.trimmed();
}

int extractDurationSec(const QVariantMap& song) {
    int d = song.value(QStringLiteral("duration_sec")).toInt();
    if (d <= 0) d = song.value(QStringLiteral("duration")).toInt();
    if (d > 7200) d /= 1000; // guard accidental ms value
    return qMax(0, d);
}

QString extractSongTitle(const QVariantMap& song) {
    const QString n = song.value(QStringLiteral("name")).toString().trimmed();
    if (!n.isEmpty()) return n;
    return song.value(QStringLiteral("title")).toString().trimmed();
}

bool hasNoiseOnlyTag(const QString& innerLower) {
    static const QRegularExpression kNoiseRe(
        QStringLiteral("^\\s*(radio edit|single|single version|album version|original mix|original|remaster(ed)?(\\s+\\d{4})?|from\\b.*|feat\\.?\\b.*|ft\\.?\\b.*|with\\b.*|explicit|clean|audio|video|official(\\s+(audio|video|music video|lyric video))?|lyrical|lyric(s)?|hd|4k|full\\s+song|mp3|\\d{4})\\s*$"),
        QRegularExpression::CaseInsensitiveOption);
    return kNoiseRe.match(innerLower).hasMatch();
}

int leadingNumberPrefix(const QString& baseName) {
    static const QRegularExpression kPrefix(QStringLiteral("^(\\d{1,4})\\s*[-._]\\s*"));
    const auto m = kPrefix.match(baseName.trimmed());
    if (!m.hasMatch()) return 0;
    return m.captured(1).toInt();
}

QString stripLeadingNumberPrefix(QString baseName) {
    static const QRegularExpression kPrefix(QStringLiteral("^\\d{1,4}\\s*[-._]\\s*"));
    return baseName.remove(kPrefix).trimmed();
}

} // namespace

QString SongDeduplicator::extractVariantTag(const QString& rawTitle) {
    const QString low = Id3TagWriter::transliterateToAscii(rawTitle).toLower();
    static const QList<QPair<QString, QString>> kVariants = {
        {QStringLiteral("remix"), QStringLiteral("remix")},
        {QStringLiteral("acoustic"), QStringLiteral("acoustic")},
        {QStringLiteral("unplugged"), QStringLiteral("acoustic")},
        {QStringLiteral("live"), QStringLiteral("live")},
        {QStringLiteral("instrumental"), QStringLiteral("instrumental")},
        {QStringLiteral("karaoke"), QStringLiteral("karaoke")},
        {QStringLiteral("slowed"), QStringLiteral("slowed")},
        {QStringLiteral("reverb"), QStringLiteral("slowed")},
        {QStringLiteral("lofi"), QStringLiteral("lofi")},
        {QStringLiteral("lo-fi"), QStringLiteral("lofi")},
        {QStringLiteral("club mix"), QStringLiteral("club")},
        {QStringLiteral("extended"), QStringLiteral("extended")},
        {QStringLiteral("mashup"), QStringLiteral("mashup")},
        {QStringLiteral("cover"), QStringLiteral("cover")},
        {QStringLiteral("sped up"), QStringLiteral("spedup")},
        {QStringLiteral("nightcore"), QStringLiteral("spedup")},
        {QStringLiteral("reprise"), QStringLiteral("reprise")},
        {QStringLiteral("demo"), QStringLiteral("demo")},
        {QStringLiteral("unreleased"), QStringLiteral("unreleased")},
        {QStringLiteral("part 2"), QStringLiteral("pt2")},
        {QStringLiteral("pt. 2"), QStringLiteral("pt2")},
        {QStringLiteral("pt 2"), QStringLiteral("pt2")},
        {QStringLiteral("version 2"), QStringLiteral("v2")},
        {QStringLiteral("8d"), QStringLiteral("8d")}
    };

    QStringList tags;
    for (const auto& pair : kVariants) {
        const QRegularExpression re(QStringLiteral("\\b") + QRegularExpression::escape(pair.first) + QStringLiteral("\\b"));
        if (re.match(low).hasMatch() && !tags.contains(pair.second)) {
            tags.append(pair.second);
        }
    }
    tags.sort();
    return tags.join(QLatin1Char('+'));
}

QString SongDeduplicator::canonicalTitle(const QString& rawTitle) {
    QString s = Id3TagWriter::transliterateToAscii(rawTitle);
    // Strip parenthetical / bracketed noise tokens, preserving meaningful version words
    static const QRegularExpression kParen(QStringLiteral("\\(([^()]*)\\)|\\[([^\\[\\]]*)\\]"));
    QString stripped;
    int last = 0;
    auto it = kParen.globalMatch(s);
    while (it.hasNext()) {
        const auto m = it.next();
        stripped.append(s.mid(last, m.capturedStart() - last));
        const QString inner = (m.captured(1).isEmpty() ? m.captured(2) : m.captured(1)).trimmed();
        if (!hasNoiseOnlyTag(inner)) {
            // Retain distinctive version words only
            const QString var = extractVariantTag(inner);
            if (!var.isEmpty()) {
                stripped.append(QLatin1Char(' ')).append(var);
            }
        }
        last = m.capturedEnd();
    }
    stripped.append(s.mid(last));
    s = stripped;

    // Strip trailing " - Radio Edit", " - From ...", " - Remastered 2020", " feat. ..."
    static const QRegularExpression kDashNoise(
        QStringLiteral("\\s+-\\s+(radio edit|single|single version|album version|original mix|remaster(ed)?(\\s+\\d{4})?|from\\b.*|official\\b.*|audio|explicit|clean|mp3)\\s*$"),
        QRegularExpression::CaseInsensitiveOption);
    s.remove(kDashNoise);
    static const QRegularExpression kFeatTrail(QStringLiteral("\\s+(feat|ft)\\.?\\s+.*$"),
                                               QRegularExpression::CaseInsensitiveOption);
    s.remove(kFeatTrail);

    return normalizeSpacesAndPunct(s);
}

QStringList SongDeduplicator::normalizedArtistTokens(const QString& rawArtist) {
    QString s = Id3TagWriter::transliterateToAscii(rawArtist).toLower();
    static const QRegularExpression kSplit(QStringLiteral("[,&;/]|\\bfeat\\.?\\b|\\bft\\.?\\b|\\bwith\\b|\\s+x\\s+"),
                                           QRegularExpression::CaseInsensitiveOption);
    const QStringList parts = s.split(kSplit, Qt::SkipEmptyParts);
    QStringList out;
    for (const QString& p : parts) {
        const QString norm = normalizeSpacesAndPunct(p);
        if (!norm.isEmpty() && !out.contains(norm)) {
            out.append(norm);
        }
    }
    return out;
}

QString SongDeduplicator::canonicalPrimaryArtist(const QString& rawArtist) {
    const QStringList toks = normalizedArtistTokens(rawArtist);
    return toks.isEmpty() ? QString() : toks.first();
}

SongFingerprint SongDeduplicator::computeFingerprint(const QString& title, const QString& artist,
                                                     int durationSec, const QString& songId) {
    SongFingerprint fp;
    fp.songId = songId.trimmed();
    fp.variantTag = extractVariantTag(title);
    fp.normTitle = canonicalTitle(title);
    fp.artistTokens = normalizedArtistTokens(artist);
    fp.normArtist = fp.artistTokens.isEmpty() ? QString() : fp.artistTokens.first();
    fp.durationSec = qMax(0, durationSec);
    return fp;
}

SongFingerprint SongDeduplicator::computeFingerprint(const QVariantMap& song) {
    return computeFingerprint(extractSongTitle(song),
                              song.value(QStringLiteral("artist")).toString(),
                              extractDurationSec(song),
                              song.value(QStringLiteral("id")).toString());
}

bool SongDeduplicator::isSameSong(const SongFingerprint& a, const SongFingerprint& b) {
    if (!a.songId.isEmpty() && !b.songId.isEmpty() && a.songId == b.songId) {
        return true;
    }
    if (a.normTitle.isEmpty() || b.normTitle.isEmpty()) return false;
    if (a.normTitle != b.normTitle) return false;
    if (a.variantTag != b.variantTag) return false;

    // Require artist overlap when both have artist names
    if (!a.artistTokens.isEmpty() && !b.artistTokens.isEmpty()) {
        bool overlap = false;
        for (const QString& ta : a.artistTokens) {
            if (b.artistTokens.contains(ta)) {
                overlap = true;
                break;
            }
        }
        if (!overlap) return false;
    } else if (a.normArtist != b.normArtist) {
        // One has artist and the other doesn't — only treat as same if title is distinctive (>=6 chars)
        if (a.normTitle.size() < 6) return false;
    }

    if (a.durationSec > 0 && b.durationSec > 0) {
        return qAbs(a.durationSec - b.durationSec) <= 4;
    }
    return true;
}

bool SongDeduplicator::matchesAny(const SongFingerprint& candidate,
                                  const QList<FolderManifestEntry>& existing,
                                  QString* matchedFileOut) {
    for (const FolderManifestEntry& e : existing) {
        SongFingerprint ef;
        ef.songId = e.songId;
        ef.normTitle = e.normTitle;
        ef.normArtist = e.normArtist;
        ef.artistTokens = e.normArtist.isEmpty() ? QStringList() : normalizedArtistTokens(e.normArtist);
        ef.variantTag = e.variantTag;
        ef.durationSec = e.durationSec;
        if (isSameSong(candidate, ef)) {
            if (matchedFileOut) *matchedFileOut = e.fileName;
            return true;
        }
    }
    return false;
}

bool SongDeduplicator::matchesAny(const SongFingerprint& candidate,
                                  const QList<SongFingerprint>& existing,
                                  int* matchedIndexOut) {
    for (int i = 0; i < existing.size(); ++i) {
        if (isSameSong(candidate, existing.at(i))) {
            if (matchedIndexOut) *matchedIndexOut = i;
            return true;
        }
    }
    return false;
}

int SongDeduplicator::qualityRank(const QVariantMap& song) {
    int score = 0;
    const QString localPath = song.value(QStringLiteral("local_path")).toString();
    if (!localPath.isEmpty() && QFileInfo::exists(localPath)) score += 40;
    const QVariantMap br = song.value(QStringLiteral("bitrate_urls")).toMap();
    if (!br.value(QStringLiteral("320kbps")).toString().trimmed().isEmpty()) score += 25;
    else if (!br.value(QStringLiteral("160kbps")).toString().trimmed().isEmpty()) score += 12;
    if (!song.value(QStringLiteral("cover")).toString().trimmed().isEmpty()) score += 8;
    if (!song.value(QStringLiteral("album_name")).toString().trimmed().isEmpty()) score += 6;
    if (!song.value(QStringLiteral("year")).toString().trimmed().isEmpty()) score += 4;
    if (extractDurationSec(song) > 0) score += 4;
    // Slight preference for clean shorter title without redundant "(Radio Edit)" noise
    const int titleLen = extractSongTitle(song).size();
    score -= qMin(10, titleLen / 12);
    return score;
}

QVariantList SongDeduplicator::dedupeTrackList(const QVariantList& tracks, QSet<int>* droppedIndicesOut) {
    if (droppedIndicesOut) droppedIndicesOut->clear();
    QList<SongFingerprint> keptFps;
    QList<int> keptOrigIndices;
    QVariantList kept;

    for (int i = 0; i < tracks.size(); ++i) {
        const QVariantMap m = tracks.at(i).toMap();
        if (m.isEmpty()) continue;
        const SongFingerprint fp = computeFingerprint(m);
        int dupIdx = -1;
        if (matchesAny(fp, keptFps, &dupIdx)) {
            if (qualityRank(m) > qualityRank(kept.at(dupIdx).toMap())) {
                if (droppedIndicesOut) droppedIndicesOut->insert(keptOrigIndices.at(dupIdx));
                kept[dupIdx] = m;
                keptFps[dupIdx] = fp;
                keptOrigIndices[dupIdx] = i;
            } else {
                if (droppedIndicesOut) droppedIndicesOut->insert(i);
            }
            continue;
        }
        kept.append(m);
        keptFps.append(fp);
        keptOrigIndices.append(i);
    }
    return kept;
}

QString SongDeduplicator::manifestPathForDir(const QString& destDir) {
    return QDir(destDir).filePath(QStringLiteral(".auroraplay_manifest.json"));
}

bool SongDeduplicator::peekId3TitleArtist(const QString& mp3Path, QString* titleOut, QString* artistOut) {
    if (titleOut) titleOut->clear();
    if (artistOut) artistOut->clear();
    QFile f(mp3Path);
    if (!f.open(QIODevice::ReadOnly)) return false;

    const QByteArray hdr = f.read(10);
    if (hdr.size() < 10 || hdr[0] != 'I' || hdr[1] != 'D' || hdr[2] != '3') return false;
    const auto* u = reinterpret_cast<const unsigned char*>(hdr.constData());
    const unsigned char version = u[3];
    if (version != 3 && version != 4) return false;

    const quint32 tagSize = decodeSyncsafe(u + 6);
    const qint64 readLen = qMin<qint64>(tagSize, 64 * 1024);
    const QByteArray body = f.read(readLen);

    int pos = 0;
    bool foundAny = false;
    while (pos + 10 <= body.size()) {
        if (body[pos] == '\0') break; // padding
        const QByteArray fid = body.mid(pos, 4);
        const auto* fp = reinterpret_cast<const unsigned char*>(body.constData() + pos + 4);
        const quint32 fsize = (version == 4) ? decodeSyncsafe(fp) : qFromBigEndian<quint32>(fp);
        pos += 10;
        if (fsize == 0 || pos + static_cast<qint64>(fsize) > body.size()) break;
        if (fid == "TIT2" && titleOut && titleOut->isEmpty()) {
            *titleOut = decodeId3Text(body.mid(pos, static_cast<int>(fsize)));
            foundAny = foundAny || !titleOut->isEmpty();
        } else if (fid == "TPE1" && artistOut && artistOut->isEmpty()) {
            *artistOut = decodeId3Text(body.mid(pos, static_cast<int>(fsize)));
            foundAny = foundAny || !artistOut->isEmpty();
        }
        if ((!titleOut || !titleOut->isEmpty()) && (!artistOut || !artistOut->isEmpty())) {
            break;
        }
        pos += static_cast<int>(fsize);
    }
    return foundAny;
}

FolderIndex SongDeduplicator::loadFolderIndex(const QString& destDir) {
    FolderIndex idx;
    if (destDir.trimmed().isEmpty()) return idx;
    QDir dir(destDir);
    if (!dir.exists()) return idx;

    QSet<QString> knownFilesLower;
    QFile mf(manifestPathForDir(destDir));
    if (mf.open(QIODevice::ReadOnly)) {
        const QJsonDocument doc = QJsonDocument::fromJson(mf.readAll());
        if (doc.isObject()) {
            const QJsonObject obj = doc.object();
            idx.lastTrackNumber = qMax(0, obj.value(QStringLiteral("last_track_number")).toInt());
            const QJsonArray arr = obj.value(QStringLiteral("entries")).toArray();
            for (const QJsonValue& v : arr) {
                const QJsonObject eo = v.toObject();
                FolderManifestEntry e;
                e.fileName = eo.value(QStringLiteral("file")).toString();
                if (e.fileName.isEmpty() || !QFileInfo::exists(dir.filePath(e.fileName))) {
                    continue; // ignore deleted files so users can re-download if removed
                }
                e.songId = eo.value(QStringLiteral("song_id")).toString();
                e.normTitle = eo.value(QStringLiteral("norm_title")).toString();
                e.normArtist = eo.value(QStringLiteral("norm_artist")).toString();
                e.variantTag = eo.value(QStringLiteral("variant_tag")).toString();
                e.durationSec = eo.value(QStringLiteral("duration_sec")).toInt();
                e.exportedAtMs = eo.value(QStringLiteral("exported_at")).toInteger();
                knownFilesLower.insert(e.fileName.toLower());
                idx.entries.append(e);
            }
        }
    }

    // Scan existing *.mp3 files for continuation numbering AND legacy/unindexed dedup
    const QFileInfoList files = dir.entryInfoList({QStringLiteral("*.mp3")}, QDir::Files | QDir::NoSymLinks);
    for (const QFileInfo& fi : files) {
        const QString base = fi.completeBaseName();
        const int pfx = leadingNumberPrefix(base);
        if (pfx > idx.highestFilePrefix) idx.highestFilePrefix = pfx;

        if (knownFilesLower.contains(fi.fileName().toLower())) continue;

        QString title;
        QString artist;
        peekId3TitleArtist(fi.absoluteFilePath(), &title, &artist);
        if (title.isEmpty()) {
            const QString cleanedBase = stripLeadingNumberPrefix(base);
            const int sep = cleanedBase.indexOf(QStringLiteral(" - "));
            if (sep > 0) {
                artist = cleanedBase.left(sep).trimmed();
                title = cleanedBase.mid(sep + 3).trimmed();
            } else {
                title = cleanedBase;
            }
        }
        const SongFingerprint fp = computeFingerprint(title, artist);
        if (fp.normTitle.isEmpty()) continue;

        FolderManifestEntry e;
        e.fileName = fi.fileName();
        e.normTitle = fp.normTitle;
        e.normArtist = fp.normArtist;
        e.variantTag = fp.variantTag;
        idx.entries.append(e);
    }
    return idx;
}

bool SongDeduplicator::saveFolderIndex(const QString& destDir, const FolderIndex& index, QString* errorOut) {
    QJsonArray arr;
    for (const FolderManifestEntry& e : index.entries) {
        QJsonObject eo;
        eo.insert(QStringLiteral("file"), e.fileName);
        if (!e.songId.isEmpty()) eo.insert(QStringLiteral("song_id"), e.songId);
        eo.insert(QStringLiteral("norm_title"), e.normTitle);
        if (!e.normArtist.isEmpty()) eo.insert(QStringLiteral("norm_artist"), e.normArtist);
        if (!e.variantTag.isEmpty()) eo.insert(QStringLiteral("variant_tag"), e.variantTag);
        if (e.durationSec > 0) eo.insert(QStringLiteral("duration_sec"), e.durationSec);
        if (e.exportedAtMs > 0) eo.insert(QStringLiteral("exported_at"), e.exportedAtMs);
        arr.append(eo);
    }
    QJsonObject root;
    root.insert(QStringLiteral("version"), 1);
    root.insert(QStringLiteral("last_track_number"), qMax(index.lastTrackNumber, index.highestFilePrefix));
    root.insert(QStringLiteral("entries"), arr);
    return RemovableDrives::writeBytesAndFlush(QJsonDocument(root).toJson(QJsonDocument::Indented),
                                               manifestPathForDir(destDir), errorOut);
}

void SongDeduplicator::recordExportedSong(FolderIndex& index, const QString& fileName,
                                          int trackNumberAssigned, const QVariantMap& song) {
    if (trackNumberAssigned > index.lastTrackNumber) {
        index.lastTrackNumber = trackNumberAssigned;
    }
    const int pfx = leadingNumberPrefix(QFileInfo(fileName).completeBaseName());
    if (pfx > index.highestFilePrefix) {
        index.highestFilePrefix = pfx;
    }
    const SongFingerprint fp = computeFingerprint(song);
    FolderManifestEntry entry;
    entry.fileName = fileName;
    entry.songId = fp.songId;
    entry.normTitle = fp.normTitle;
    entry.normArtist = fp.normArtist;
    entry.variantTag = fp.variantTag;
    entry.durationSec = fp.durationSec;
    entry.exportedAtMs = QDateTime::currentMSecsSinceEpoch();

    for (int i = 0; i < index.entries.size(); ++i) {
        if (QString::compare(index.entries.at(i).fileName, fileName, Qt::CaseInsensitive) == 0) {
            index.entries[i] = entry;
            return;
        }
    }
    index.entries.append(entry);
}

int SongDeduplicator::detectNextTrackNumber(const QString& destDir) {
    return loadFolderIndex(destDir).nextTrackNumber();
}

QString SongDeduplicator::formatTrackNumber(int number, int maxNumberHint) {
    const int digits = qMax(2, static_cast<int>(QString::number(qMax(number, maxNumberHint)).size()));
    return QStringLiteral("%1").arg(qMax(1, number), digits, 10, QLatin1Char('0'));
}

bool SongDeduplicator::appendM3uUnique(const QString& m3uPath, const QStringList& relativeFiles,
                                       bool asciiOnly, QString* errorOut) {
    QStringList lines;
    QSet<QString> seenLower;

    QFile existing(m3uPath);
    if (existing.open(QIODevice::ReadOnly)) {
        const QString content = QString::fromUtf8(existing.readAll());
        existing.close();
        const QStringList rawLines = content.split(QRegularExpression(QStringLiteral("\\r?\\n")), Qt::SkipEmptyParts);
        for (const QString& ln : rawLines) {
            const QString t = ln.trimmed();
            if (t.isEmpty() || t.startsWith(QLatin1Char('#'))) continue;
            const QString key = t.toLower();
            if (!seenLower.contains(key)) {
                seenLower.insert(key);
                lines.append(asciiOnly ? Id3TagWriter::transliterateToAscii(t) : t);
            }
        }
    }

    for (const QString& rel : relativeFiles) {
        const QString t = (asciiOnly ? Id3TagWriter::transliterateToAscii(rel) : rel).trimmed();
        if (t.isEmpty()) continue;
        const QString key = t.toLower();
        if (!seenLower.contains(key)) {
            seenLower.insert(key);
            lines.append(t);
        }
    }

    QString out = QStringLiteral("#EXTM3U\n");
    for (const QString& ln : lines) {
        out.append(ln).append(QLatin1Char('\n'));
    }
    return RemovableDrives::writeBytesAndFlush(asciiOnly ? out.toLatin1() : out.toUtf8(), m3uPath, errorOut);
}
