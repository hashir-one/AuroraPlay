#pragma once

#include <QByteArray>
#include <QString>

class QIODevice;

struct Id3Metadata {
    QString title;
    QString artist;
    QString album;
    QString year;
    int trackNumber = 0;
    QByteArray coverBytes;
    bool carStereoMode = false;
    bool embedArt = true;
};

class Id3TagWriter {
public:
    static QString transliterateToAscii(const QString& input);
    static QString sanitizeFat32FileName(const QString& raw, bool asciiOnly, int maxLen = 64);
    static QByteArray prepareCoverArt(const QByteArray& rawBytes, bool carStereoMode, QString* outMime = nullptr);
    static qint64 findLeadingId3EndOffset(QIODevice& dev);
    static QByteArray buildTag(const Id3Metadata& meta);
    static bool rewriteFileWithTag(const QString& mp3Path, const Id3Metadata& meta, QString* errorOut = nullptr);
};
