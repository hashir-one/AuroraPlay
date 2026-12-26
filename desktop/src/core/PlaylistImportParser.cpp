#include "core/PlaylistImportParser.hpp"

#include "core/SongDeduplicator.hpp"

#include <QFileInfo>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QRegularExpression>
#include <QSet>
#include <algorithm>

namespace {

QList<QStringList> parseRfc4180Csv(const QString& text) {
    QList<QStringList> rows;
    QStringList curRow;
    QString curField;
    bool inQuotes = false;

    for (int i = 0; i < text.size(); ++i) {
        const QChar ch = text.at(i);
        if (inQuotes) {
            if (ch == QLatin1Char('"')) {
                if (i + 1 < text.size() && text.at(i + 1) == QLatin1Char('"')) {
                    curField.append(QLatin1Char('"'));
                    ++i;
                } else {
                    inQuotes = false;
                }
            } else {
                curField.append(ch);
            }
        } else {
            if (ch == QLatin1Char('"') && curField.isEmpty()) {
                inQuotes = true;
            } else if (ch == QLatin1Char(',')) {
                curRow.append(curField.trimmed());
                curField.clear();
            } else if (ch == QLatin1Char('\n')) {
                curRow.append(curField.trimmed());
                curField.clear();
                bool anyNonEmpty = false;
                for (const QString& f : curRow) {
                    if (!f.isEmpty()) { anyNonEmpty = true; break; }
                }
                if (anyNonEmpty) rows.append(curRow);
                curRow.clear();
            } else if (ch == QLatin1Char('\r')) {
                continue;
            } else {
                curField.append(ch);
            }
        }
    }
    if (!curField.isEmpty() || !curRow.isEmpty()) {
        curRow.append(curField.trimmed());
        bool anyNonEmpty = false;
        for (const QString& f : curRow) {
            if (!f.isEmpty()) { anyNonEmpty = true; break; }
        }
        if (anyNonEmpty) rows.append(curRow);
    }
    return rows;
}

int findHeaderColumn(const QStringList& headersLower, const QStringList& candidates) {
    for (const QString& cand : candidates) {
        for (int i = 0; i < headersLower.size(); ++i) {
            if (headersLower.at(i) == cand) return i;
        }
    }
    for (const QString& cand : candidates) {
        for (int i = 0; i < headersLower.size(); ++i) {
            if (headersLower.at(i).contains(cand)) return i;
        }
    }
    return -1;
}

QSet<QString> wordTokens(const QString& norm) {
    QSet<QString> out;
    for (const QString& w : norm.split(QLatin1Char(' '), Qt::SkipEmptyParts)) {
        if (!w.isEmpty()) out.insert(w);
    }
    return out;
}

double jaccardSimilarity(const QSet<QString>& a, const QSet<QString>& b) {
    if (a.isEmpty() || b.isEmpty()) return 0.0;
    int inter = 0;
    for (const QString& tok : a) {
        if (b.contains(tok)) ++inter;
    }
    const int uni = a.size() + b.size() - inter;
    return uni > 0 ? static_cast<double>(inter) / static_cast<double>(uni) : 0.0;
}

void splitArtistTitleHeuristic(const QString& line, QString& artistOut, QString& titleOut) {
    artistOut.clear();
    titleOut.clear();
    if (line.contains(QStringLiteral(" | "))) {
        const auto parts = line.split(QStringLiteral(" | "));
        titleOut = parts.value(0).trimmed();
        artistOut = parts.value(1).trimmed();
        return;
    }
    static const QRegularExpression kDash(QStringLiteral("\\s+[-\u2013\u2014]\\s+"));
    const auto m = kDash.match(line);
    if (m.hasMatch()) {
        artistOut = line.left(m.capturedStart()).trimmed();
        titleOut = line.mid(m.capturedEnd()).trimmed();
        return;
    }
    static const QRegularExpression kBy(QStringLiteral("\\s+by\\s+"), QRegularExpression::CaseInsensitiveOption);
    const auto mb = kBy.match(line);
    if (mb.hasMatch()) {
        titleOut = line.left(mb.capturedStart()).trimmed();
        artistOut = line.mid(mb.capturedEnd()).trimmed();
        return;
    }
    titleOut = line.trimmed();
}

int parseDurationFlexible(const QString& raw, bool isMsColumn) {
    const QString s = raw.trimmed();
    if (s.isEmpty()) return 0;
    if (s.contains(QLatin1Char(':'))) {
        const QStringList parts = s.split(QLatin1Char(':'));
        if (parts.size() == 2) {
            return qMax(0, parts[0].toInt() * 60 + parts[1].toInt());
        }
        if (parts.size() == 3) {
            return qMax(0, parts[0].toInt() * 3600 + parts[1].toInt() * 60 + parts[2].toInt());
        }
    }
    bool ok = false;
    const double val = s.toDouble(&ok);
    if (!ok || val <= 0.0) return 0;
    if (isMsColumn || val > 3600.0) {
        return qRound(val / 1000.0);
    }
    return qRound(val);
}

} // namespace

QString ImportedTrackRequest::searchQuery() const {
    if (!title.isEmpty() && !artist.isEmpty()) {
        return QStringLiteral("%1 %2").arg(title, artist).trimmed();
    }
    if (!title.isEmpty()) return title.trimmed();
    if (!artist.isEmpty()) return artist.trimmed();
    return rawLine.trimmed();
}

QString PlaylistImportParser::extractSpotifyPlaylistId(const QString& input) {
    const QString s = input.trimmed();
    if (s.isEmpty()) return {};
    static const QRegularExpression kUriRe(QStringLiteral("spotify:playlist:([A-Za-z0-9]{16,30})"));
    if (const auto m = kUriRe.match(s); m.hasMatch()) return m.captured(1);

    static const QRegularExpression kUrlRe(QStringLiteral("open\\.spotify\\.com/(?:intl-[a-z-]+/)?(?:embed/)?playlist/([A-Za-z0-9]{16,30})"));
    if (const auto m = kUrlRe.match(s); m.hasMatch()) return m.captured(1);

    static const QRegularExpression kBareRe(QStringLiteral("^([A-Za-z0-9]{22})$"));
    if (const auto m = kBareRe.match(s); m.hasMatch()) return m.captured(1);
    return {};
}

QList<ImportedTrackRequest> PlaylistImportParser::parseBulkText(const QString& rawText) {
    QList<ImportedTrackRequest> out;
    static const QRegularExpression kLineSplit(QStringLiteral("\\r?\\n"));
    static const QRegularExpression kBulletPrefix(QStringLiteral("^\\s*(?:\\d{1,4}[.):\\-]\\s+|[-*\u2022]\\s+)"));

    const QStringList lines = rawText.split(kLineSplit);
    for (const QString& raw : lines) {
        QString line = raw.trimmed();
        if (line.isEmpty() || line.startsWith(QLatin1Char('#'))) continue;
        line.remove(kBulletPrefix);
        line = line.trimmed();
        if (line.isEmpty()) continue;

        ImportedTrackRequest req;
        req.rawLine = line;
        splitArtistTitleHeuristic(line, req.artist, req.title);
        if (!req.title.isEmpty()) {
            out.append(req);
        }
    }
    return out;
}

QList<ImportedTrackRequest> PlaylistImportParser::parseCsvContent(const QByteArray& utf8Bytes, QString* outFormat) {
    QByteArray data = utf8Bytes;
    if (data.startsWith("\xEF\xBB\xBF")) data = data.mid(3);
    const QList<QStringList> rows = parseRfc4180Csv(QString::fromUtf8(data));
    if (rows.isEmpty()) return {};

    QStringList headersLower;
    for (const QString& h : rows.first()) {
        headersLower.append(h.trimmed().toLower());
    }

    const int titleCol = findHeaderColumn(headersLower, {QStringLiteral("track name"), QStringLiteral("title"), QStringLiteral("song"), QStringLiteral("name")});
    const int artistCol = findHeaderColumn(headersLower, {QStringLiteral("artist name(s)"), QStringLiteral("artist names"), QStringLiteral("artists"), QStringLiteral("artist")});
    const int albumCol = findHeaderColumn(headersLower, {QStringLiteral("album name"), QStringLiteral("album")});
    const int durMsCol = findHeaderColumn(headersLower, {QStringLiteral("duration (ms)"), QStringLiteral("track duration (ms)"), QStringLiteral("duration_ms")});
    const int durSecCol = (durMsCol >= 0) ? -1 : findHeaderColumn(headersLower, {QStringLiteral("duration"), QStringLiteral("length")});
    const int dateCol = findHeaderColumn(headersLower, {QStringLiteral("release date"), QStringLiteral("year")});
    const int uriCol = findHeaderColumn(headersLower, {QStringLiteral("track uri"), QStringLiteral("spotify uri"), QStringLiteral("spotify id")});

    QList<ImportedTrackRequest> out;
    if (titleCol < 0) {
        // Headerless fallback: col0 = title (or "Artist - Title"), col1 = artist
        if (outFormat) *outFormat = QStringLiteral("Generic CSV");
        for (const QStringList& r : rows) {
            if (r.isEmpty()) continue;
            ImportedTrackRequest req;
            if (r.size() >= 2 && !r.at(1).isEmpty()) {
                req.title = r.at(0);
                req.artist = r.at(1);
                req.rawLine = req.artist + QStringLiteral(" - ") + req.title;
            } else {
                req.rawLine = r.at(0);
                splitArtistTitleHeuristic(r.at(0), req.artist, req.title);
            }
            if (!req.title.isEmpty()) out.append(req);
        }
        return out;
    }

    if (outFormat) {
        if (headersLower.contains(QStringLiteral("track uri")) || headersLower.contains(QStringLiteral("artist name(s)"))) {
            *outFormat = QStringLiteral("Exportify Spotify CSV");
        } else {
            *outFormat = QStringLiteral("CSV Playlist");
        }
    }

    for (int i = 1; i < rows.size(); ++i) {
        const QStringList& r = rows.at(i);
        if (titleCol >= r.size()) continue;
        const QString title = r.at(titleCol).trimmed();
        if (title.isEmpty()) continue;

        ImportedTrackRequest req;
        req.title = title;
        if (artistCol >= 0 && artistCol < r.size()) {
            req.artist = r.at(artistCol).trimmed();
            // Exportify separates multiple artists with semicolons
            req.artist.replace(QLatin1Char(';'), QStringLiteral(", "));
        }
        if (albumCol >= 0 && albumCol < r.size()) req.album = r.at(albumCol).trimmed();
        if (durMsCol >= 0 && durMsCol < r.size()) req.durationSec = parseDurationFlexible(r.at(durMsCol), true);
        else if (durSecCol >= 0 && durSecCol < r.size()) req.durationSec = parseDurationFlexible(r.at(durSecCol), false);
        if (dateCol >= 0 && dateCol < r.size()) req.year = r.at(dateCol).trimmed().left(4);
        if (uriCol >= 0 && uriCol < r.size()) {
            QString u = r.at(uriCol).trimmed();
            if (u.startsWith(QStringLiteral("spotify:track:"))) u = u.mid(14);
            req.spotifyId = u;
        }
        req.rawLine = req.artist.isEmpty() ? req.title : (req.artist + QStringLiteral(" - ") + req.title);
        out.append(req);
    }
    return out;
}

QList<ImportedTrackRequest> PlaylistImportParser::parseM3uContent(const QByteArray& utf8Bytes) {
    QByteArray data = utf8Bytes;
    if (data.startsWith("\xEF\xBB\xBF")) data = data.mid(3);
    const QStringList lines = QString::fromUtf8(data).split(QRegularExpression(QStringLiteral("\\r?\\n")));

    QList<ImportedTrackRequest> out;
    int pendingDur = 0;
    QString pendingMeta;

    for (const QString& raw : lines) {
        const QString line = raw.trimmed();
        if (line.isEmpty()) continue;
        if (line.startsWith(QStringLiteral("#EXTINF:"), Qt::CaseInsensitive)) {
            const int comma = line.indexOf(QLatin1Char(','));
            if (comma > 8) {
                pendingDur = qMax(0, line.mid(8, comma - 8).trimmed().toInt());
                pendingMeta = line.mid(comma + 1).trimmed();
            }
            continue;
        }
        if (line.startsWith(QLatin1Char('#'))) continue;

        ImportedTrackRequest req;
        req.durationSec = pendingDur;
        if (!pendingMeta.isEmpty()) {
            req.rawLine = pendingMeta;
            splitArtistTitleHeuristic(pendingMeta, req.artist, req.title);
        } else {
            const QString base = QFileInfo(line).completeBaseName();
            static const QRegularExpression kNumPfx(QStringLiteral("^\\d{1,4}\\s*[-._]\\s*"));
            const QString cleaned = QString(base).remove(kNumPfx).trimmed();
            req.rawLine = cleaned;
            splitArtistTitleHeuristic(cleaned, req.artist, req.title);
        }
        pendingDur = 0;
        pendingMeta.clear();
        if (!req.title.isEmpty()) out.append(req);
    }
    return out;
}

QList<ImportedTrackRequest> PlaylistImportParser::parseSpotifyEmbedDocument(const QByteArray& htmlOrJson,
                                                                            QString* outPlaylistName,
                                                                            bool* outTruncated,
                                                                            QString* outError) {
    if (outPlaylistName) outPlaylistName->clear();
    if (outTruncated) *outTruncated = false;
    if (outError) outError->clear();

    QByteArray jsonBytes = htmlOrJson.trimmed();
    if (!jsonBytes.startsWith('{')) {
        const QString html = QString::fromUtf8(htmlOrJson);
        static const QRegularExpression kNextData(
            QStringLiteral("<script[^>]+id=\"__NEXT_DATA__\"[^>]*>([\\s\\S]*?)</script>"),
            QRegularExpression::CaseInsensitiveOption);
        const auto m = kNextData.match(html);
        if (!m.hasMatch()) {
            if (outError) *outError = QStringLiteral("Spotify embed did not return playlist data");
            return {};
        }
        jsonBytes = m.captured(1).toUtf8();
    }

    QJsonParseError perr{};
    const QJsonDocument doc = QJsonDocument::fromJson(jsonBytes, &perr);
    if (perr.error != QJsonParseError::NoError || !doc.isObject()) {
        if (outError) *outError = QStringLiteral("Failed parsing Spotify playlist payload");
        return {};
    }

    const QJsonObject root = doc.object();
    const QJsonObject entity = root.value(QStringLiteral("props")).toObject()
                                   .value(QStringLiteral("pageProps")).toObject()
                                   .value(QStringLiteral("state")).toObject()
                                   .value(QStringLiteral("data")).toObject()
                                   .value(QStringLiteral("entity")).toObject();
    if (entity.isEmpty()) {
        if (outError) *outError = QStringLiteral("Playlist is private, restricted, or unavailable without sign-in");
        return {};
    }

    if (outPlaylistName) {
        *outPlaylistName = entity.value(QStringLiteral("name")).toString().trimmed();
        if (outPlaylistName->isEmpty()) {
            *outPlaylistName = entity.value(QStringLiteral("title")).toString().trimmed();
        }
    }

    const QJsonArray trackList = entity.value(QStringLiteral("trackList")).toArray();
    if (trackList.isEmpty()) {
        if (outError) *outError = QStringLiteral("Playlist returned 0 accessible tracks without sign-in");
        return {};
    }

    QList<ImportedTrackRequest> out;
    out.reserve(trackList.size());
    for (const QJsonValue& v : trackList) {
        const QJsonObject t = v.toObject();
        const QString title = t.value(QStringLiteral("title")).toString().trimmed();
        if (title.isEmpty()) continue;

        ImportedTrackRequest req;
        req.title = title;
        req.artist = t.value(QStringLiteral("subtitle")).toString().trimmed();
        req.artist.replace(QChar(0x00A0), QLatin1Char(' '));
        req.durationSec = qRound(t.value(QStringLiteral("duration")).toDouble() / 1000.0);
        QString uri = t.value(QStringLiteral("uri")).toString().trimmed();
        if (uri.startsWith(QStringLiteral("spotify:track:"))) uri = uri.mid(14);
        req.spotifyId = uri;
        req.rawLine = req.artist.isEmpty() ? req.title : (req.artist + QStringLiteral(" - ") + req.title);
        out.append(req);
    }

    if (outTruncated && trackList.size() >= 100) {
        *outTruncated = true;
    }
    return out;
}

int PlaylistImportParser::scoreCandidate(const ImportedTrackRequest& req, const QVariantMap& candidate) {
    const QString reqNormTitle = SongDeduplicator::canonicalTitle(req.title);
    const QString candTitleRaw = candidate.value(QStringLiteral("name")).toString().isEmpty()
                                     ? candidate.value(QStringLiteral("title")).toString()
                                     : candidate.value(QStringLiteral("name")).toString();
    const QString candNormTitle = SongDeduplicator::canonicalTitle(candTitleRaw);
    if (reqNormTitle.isEmpty() || candNormTitle.isEmpty()) return 0;

    // 1. Title similarity (0..55)
    double titleScore = 0.0;
    if (reqNormTitle == candNormTitle) {
        titleScore = 55.0;
    } else if (candNormTitle.contains(reqNormTitle) || reqNormTitle.contains(candNormTitle)) {
        const double ratio = static_cast<double>(qMin(reqNormTitle.size(), candNormTitle.size())) /
                             static_cast<double>(qMax(reqNormTitle.size(), candNormTitle.size()));
        titleScore = 36.0 + 17.0 * ratio;
    } else {
        titleScore = 55.0 * jaccardSimilarity(wordTokens(reqNormTitle), wordTokens(candNormTitle));
    }

    // 2. Artist similarity (0..30)
    double artistScore = 15.0;
    const QStringList reqArtists = SongDeduplicator::normalizedArtistTokens(req.artist);
    const QStringList candArtists = SongDeduplicator::normalizedArtistTokens(candidate.value(QStringLiteral("artist")).toString());
    if (!reqArtists.isEmpty() && !candArtists.isEmpty()) {
        bool primaryMatch = (reqArtists.first() == candArtists.first());
        bool anyOverlap = false;
        for (const QString& ra : reqArtists) {
            for (const QString& ca : candArtists) {
                if (ra == ca || (ra.size() >= 4 && ca.contains(ra)) || (ca.size() >= 4 && ra.contains(ca))) {
                    anyOverlap = true;
                    break;
                }
            }
            if (anyOverlap) break;
        }
        if (primaryMatch) {
            artistScore = 30.0;
        } else if (anyOverlap) {
            artistScore = 24.0;
        } else {
            const QSet<QString> rt = wordTokens(reqArtists.join(QLatin1Char(' ')));
            const QSet<QString> ct = wordTokens(candArtists.join(QLatin1Char(' ')));
            artistScore = 22.0 * jaccardSimilarity(rt, ct);
        }
    }

    // 3. Duration alignment (+15 / +8 / -12)
    double durAdj = 0.0;
    int candDur = candidate.value(QStringLiteral("duration_sec")).toInt();
    if (candDur <= 0) candDur = candidate.value(QStringLiteral("duration")).toInt();
    if (req.durationSec > 0 && candDur > 0) {
        const int diff = qAbs(req.durationSec - candDur);
        if (diff <= 3) durAdj = 15.0;
        else if (diff <= 10) durAdj = 8.0;
        else if (diff > 25) durAdj = -12.0;
    } else if (req.durationSec <= 0) {
        durAdj = 10.0; // neutral boost so exact title+artist hits >=95 without duration info
    }

    // 4. Unrequested remix/karaoke/slowed/cover penalty (-22)
    const QString reqVar = SongDeduplicator::extractVariantTag(req.title + QLatin1Char(' ') + req.artist);
    const QString candVar = SongDeduplicator::extractVariantTag(candTitleRaw);
    double varPenalty = 0.0;
    if (!candVar.isEmpty() && candVar != reqVar) {
        varPenalty = -22.0;
    }

    return qBound(0, qRound(titleScore + artistScore + durAdj + varPenalty), 100);
}
