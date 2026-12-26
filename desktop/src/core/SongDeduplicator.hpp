#pragma once

#include <QList>
#include <QSet>
#include <QString>
#include <QStringList>
#include <QVariantList>
#include <QVariantMap>

struct SongFingerprint {
    QString songId;
    QString normTitle;
    QString normArtist;
    QStringList artistTokens;
    QString variantTag;
    int durationSec = 0;
};

struct FolderManifestEntry {
    QString fileName;
    QString songId;
    QString normTitle;
    QString normArtist;
    QString variantTag;
    int durationSec = 0;
    qint64 exportedAtMs = 0;
};

struct FolderIndex {
    int lastTrackNumber = 0;
    QList<FolderManifestEntry> entries;
    int highestFilePrefix = 0;

    int nextTrackNumber() const {
        return qMax(lastTrackNumber, highestFilePrefix) + 1;
    }
};

class SongDeduplicator {
public:
    static QString extractVariantTag(const QString& rawTitle);
    static QString canonicalTitle(const QString& rawTitle);
    static QString canonicalPrimaryArtist(const QString& rawArtist);
    static QStringList normalizedArtistTokens(const QString& rawArtist);

    static SongFingerprint computeFingerprint(const QVariantMap& song);
    static SongFingerprint computeFingerprint(const QString& title, const QString& artist,
                                              int durationSec = 0, const QString& songId = QString());

    static bool isSameSong(const SongFingerprint& a, const SongFingerprint& b);
    static bool matchesAny(const SongFingerprint& candidate, const QList<FolderManifestEntry>& existing,
                           QString* matchedFileOut = nullptr);
    static bool matchesAny(const SongFingerprint& candidate, const QList<SongFingerprint>& existing,
                           int* matchedIndexOut = nullptr);

    static int qualityRank(const QVariantMap& song);
    static QVariantList dedupeTrackList(const QVariantList& tracks, QSet<int>* droppedIndicesOut = nullptr);

    static QString manifestPathForDir(const QString& destDir);
    static FolderIndex loadFolderIndex(const QString& destDir);
    static bool saveFolderIndex(const QString& destDir, const FolderIndex& index, QString* errorOut = nullptr);
    static void recordExportedSong(FolderIndex& index, const QString& fileName, int trackNumberAssigned,
                                   const QVariantMap& song);
    static int detectNextTrackNumber(const QString& destDir);
    static QString formatTrackNumber(int number, int maxNumberHint);
    static bool appendM3uUnique(const QString& m3uPath, const QStringList& relativeFiles,
                                bool asciiOnly, QString* errorOut = nullptr);

    // Quick header-only ID3v2 TIT2/TPE1 reader (<=64 KB read) for pre-existing MP3 files
    static bool peekId3TitleArtist(const QString& mp3Path, QString* titleOut, QString* artistOut);
};
