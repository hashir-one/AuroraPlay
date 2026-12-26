#pragma once

#include <QByteArray>
#include <QList>
#include <QString>
#include <QVariantMap>

struct ImportedTrackRequest {
    QString rawLine;
    QString title;
    QString artist;
    QString album;
    QString year;
    int durationSec = 0;
    QString spotifyId;

    QString searchQuery() const;
};

class PlaylistImportParser {
public:
    static QString extractSpotifyPlaylistId(const QString& input);
    static QList<ImportedTrackRequest> parseBulkText(const QString& rawText);
    static QList<ImportedTrackRequest> parseCsvContent(const QByteArray& utf8Bytes, QString* outFormat = nullptr);
    static QList<ImportedTrackRequest> parseM3uContent(const QByteArray& utf8Bytes);
    static QList<ImportedTrackRequest> parseSpotifyEmbedDocument(const QByteArray& htmlOrJson,
                                                                 QString* outPlaylistName = nullptr,
                                                                 bool* outTruncated = nullptr,
                                                                 QString* outError = nullptr);

    // Returns 0..100 match confidence score against an Aurora Music song map
    static int scoreCandidate(const ImportedTrackRequest& req, const QVariantMap& candidate);
};
