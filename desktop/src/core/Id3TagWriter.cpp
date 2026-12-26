#include "core/Id3TagWriter.hpp"

#include <QBuffer>
#include <QFile>
#include <QImage>
#include <QRegularExpression>
#include <QSet>
#include <QtEndian>
#include <algorithm>
#include <cstring>

namespace {

QByteArray encodeSyncsafe32(quint32 val) {
    QByteArray out(4, '\0');
    out[0] = static_cast<char>((val >> 21) & 0x7Fu);
    out[1] = static_cast<char>((val >> 14) & 0x7Fu);
    out[2] = static_cast<char>((val >> 7) & 0x7Fu);
    out[3] = static_cast<char>(val & 0x7Fu);
    return out;
}

quint32 decodeSyncsafe32(const unsigned char* p) {
    return (static_cast<quint32>(p[0] & 0x7Fu) << 21) |
           (static_cast<quint32>(p[1] & 0x7Fu) << 14) |
           (static_cast<quint32>(p[2] & 0x7Fu) << 7) |
           static_cast<quint32>(p[3] & 0x7Fu);
}

QByteArray encodeBigEndian32(quint32 val) {
    QByteArray out(4, '\0');
    qToBigEndian<quint32>(val, reinterpret_cast<uchar*>(out.data()));
    return out;
}

bool isPureAscii(const QString& s) {
    for (const QChar ch : s) {
        if (ch.unicode() > 0x7F) return false;
    }
    return true;
}

QByteArray encodeTextFrame(const char id[4], const QString& rawText, bool carStereoMode) {
    QString val = carStereoMode ? Id3TagWriter::transliterateToAscii(rawText) : rawText.trimmed();
    if (val.isEmpty()) return {};

    QByteArray payload;
    if (isPureAscii(val)) {
        payload.append(static_cast<char>(0x00)); // ISO-8859-1 (best for legacy car stereos)
        payload.append(val.toLatin1());
    } else {
        payload.append(static_cast<char>(0x01)); // UTF-16 with BOM
        payload.append(static_cast<char>(0xFF));
        payload.append(static_cast<char>(0xFE));
        const ushort* utf16 = val.utf16();
        payload.append(reinterpret_cast<const char*>(utf16), val.size() * 2);
    }

    QByteArray frame;
    frame.append(id, 4);
    frame.append(encodeBigEndian32(static_cast<quint32>(payload.size())));
    frame.append(static_cast<char>(0x00));
    frame.append(static_cast<char>(0x00));
    frame.append(payload);
    return frame;
}

QByteArray encodeApicFrame(const QByteArray& imgBytes, const QString& mime) {
    if (imgBytes.isEmpty() || mime.isEmpty()) return {};
    QByteArray payload;
    payload.append(static_cast<char>(0x00)); // ISO-8859-1
    payload.append(mime.toLatin1());
    payload.append(static_cast<char>(0x00));
    payload.append(static_cast<char>(0x03)); // Front cover
    payload.append(static_cast<char>(0x00)); // Empty description
    payload.append(imgBytes);

    QByteArray frame;
    frame.append("APIC", 4);
    frame.append(encodeBigEndian32(static_cast<quint32>(payload.size())));
    frame.append(static_cast<char>(0x00));
    frame.append(static_cast<char>(0x00));
    frame.append(payload);
    return frame;
}

QString detectImageMime(const QByteArray& bytes) {
    if (bytes.size() >= 3 &&
        static_cast<unsigned char>(bytes[0]) == 0xFF &&
        static_cast<unsigned char>(bytes[1]) == 0xD8 &&
        static_cast<unsigned char>(bytes[2]) == 0xFF) {
        return QStringLiteral("image/jpeg");
    }
    if (bytes.size() >= 8 &&
        std::memcmp(bytes.constData(), "\x89PNG\r\n\x1a\n", 8) == 0) {
        return QStringLiteral("image/png");
    }
    return {};
}

bool isReservedWindowsName(const QString& upperBase) {
    static const QSet<QString> kReserved = {
        QStringLiteral("CON"), QStringLiteral("PRN"), QStringLiteral("AUX"), QStringLiteral("NUL"),
        QStringLiteral("COM1"), QStringLiteral("COM2"), QStringLiteral("COM3"), QStringLiteral("COM4"),
        QStringLiteral("COM5"), QStringLiteral("COM6"), QStringLiteral("COM7"), QStringLiteral("COM8"), QStringLiteral("COM9"),
        QStringLiteral("LPT1"), QStringLiteral("LPT2"), QStringLiteral("LPT3"), QStringLiteral("LPT4"),
        QStringLiteral("LPT5"), QStringLiteral("LPT6"), QStringLiteral("LPT7"), QStringLiteral("LPT8"), QStringLiteral("LPT9")
    };
    return kReserved.contains(upperBase);
}

} // namespace

QString Id3TagWriter::transliterateToAscii(const QString& input) {
    QString s = input.normalized(QString::NormalizationForm_KD);
    s.replace(QChar(0x2013), QLatin1Char('-'));
    s.replace(QChar(0x2014), QLatin1Char('-'));
    s.replace(QChar(0x2018), QLatin1Char('\''));
    s.replace(QChar(0x2019), QLatin1Char('\''));
    s.replace(QChar(0x201C), QLatin1Char('"'));
    s.replace(QChar(0x201D), QLatin1Char('"'));
    s.replace(QChar(0x2026), QStringLiteral("..."));
    s.replace(QChar(0x00A0), QLatin1Char(' '));
    s.replace(QChar(0x2022), QLatin1Char('-'));

    QString out;
    out.reserve(s.size());
    for (const QChar ch : s) {
        const auto cat = ch.category();
        if (cat == QChar::Mark_NonSpacing || cat == QChar::Mark_SpacingCombining || cat == QChar::Mark_Enclosing) {
            continue;
        }
        const ushort u = ch.unicode();
        if (u >= 0x20 && u <= 0x7E) {
            out.append(ch);
        }
    }
    static const QRegularExpression kMultiSpace(QStringLiteral("\\s+"));
    out.replace(kMultiSpace, QStringLiteral(" "));
    return out.trimmed();
}

QString Id3TagWriter::sanitizeFat32FileName(const QString& raw, bool asciiOnly, int maxLen) {
    QString s = raw.trimmed();
    if (asciiOnly) {
        s = transliterateToAscii(s);
    }
    QString cleaned;
    cleaned.reserve(s.size());
    for (const QChar ch : s) {
        const ushort u = ch.unicode();
        if (u < 0x20 || ch == '\\' || ch == '/' || ch == ':' || ch == '*' ||
            ch == '?' || ch == '"' || ch == '<' || ch == '>' || ch == '|') {
            cleaned.append(QLatin1Char('_'));
        } else if (asciiOnly && u > 0x7E) {
            continue;
        } else {
            cleaned.append(ch);
        }
    }
    static const QRegularExpression kMultiSpace(QStringLiteral("\\s+"));
    static const QRegularExpression kMultiUnder(QStringLiteral("_+"));
    cleaned.replace(kMultiUnder, QStringLiteral("_"));
    cleaned.replace(kMultiSpace, QStringLiteral(" "));
    cleaned = cleaned.trimmed();

    while (cleaned.endsWith(QLatin1Char('.')) || cleaned.endsWith(QLatin1Char(' ')) || cleaned.endsWith(QLatin1Char('_'))) {
        cleaned.chop(1);
    }
    if (maxLen > 8 && cleaned.size() > maxLen) {
        cleaned = cleaned.left(maxLen).trimmed();
        while (cleaned.endsWith(QLatin1Char('.')) || cleaned.endsWith(QLatin1Char(' ')) || cleaned.endsWith(QLatin1Char('_'))) {
            cleaned.chop(1);
        }
    }
    if (cleaned.isEmpty()) {
        cleaned = QStringLiteral("Track");
    }
    if (isReservedWindowsName(cleaned.toUpper())) {
        cleaned.prepend(QLatin1Char('_'));
    }
    return cleaned;
}

QByteArray Id3TagWriter::prepareCoverArt(const QByteArray& rawBytes, bool carStereoMode, QString* outMime) {
    if (outMime) outMime->clear();
    if (rawBytes.isEmpty()) return {};

    QString mime = detectImageMime(rawBytes);
    if (!carStereoMode) {
        if (!mime.isEmpty()) {
            if (outMime) *outMime = mime;
            return rawBytes;
        }
        QImage img;
        if (!img.loadFromData(rawBytes)) return {};
        QByteArray jpg;
        QBuffer buf(&jpg);
        if (buf.open(QIODevice::WriteOnly) && img.save(&buf, "JPEG", 90)) {
            if (outMime) *outMime = QStringLiteral("image/jpeg");
            return jpg;
        }
        return {};
    }

    // Car Stereo / USB mode: cap to 300x300 Baseline JPEG for legacy head units
    QImage img;
    if (!img.loadFromData(rawBytes)) return {};
    if (img.width() > 300 || img.height() > 300) {
        img = img.scaled(300, 300, Qt::KeepAspectRatio, Qt::SmoothTransformation);
    }
    QByteArray jpg;
    QBuffer buf(&jpg);
    if (!buf.open(QIODevice::WriteOnly)) return {};
    if (!img.save(&buf, "JPEG", 82)) return {};
    if (outMime) *outMime = QStringLiteral("image/jpeg");
    return jpg;
}

qint64 Id3TagWriter::findLeadingId3EndOffset(QIODevice& dev) {
    const qint64 savedPos = dev.pos();
    if (!dev.seek(0)) return 0;

    qint64 offset = 0;
    // Loop in case a file has stacked ID3v2 headers
    for (int iter = 0; iter < 4; ++iter) {
        if (!dev.seek(offset)) break;
        const QByteArray hdr = dev.read(10);
        if (hdr.size() < 10 || hdr[0] != 'I' || hdr[1] != 'D' || hdr[2] != '3') {
            break;
        }
        const auto* u = reinterpret_cast<const unsigned char*>(hdr.constData());
        const unsigned char flags = u[5];
        const quint32 bodySize = decodeSyncsafe32(u + 6);
        const qint64 footer = (flags & 0x10u) ? 10 : 0;
        const qint64 next = offset + 10 + static_cast<qint64>(bodySize) + footer;
        if (next <= offset || next > dev.size()) break;
        offset = next;
    }

    dev.seek(savedPos);
    return offset;
}

QByteArray Id3TagWriter::buildTag(const Id3Metadata& meta) {
    QByteArray body;
    body.append(encodeTextFrame("TIT2", meta.title, meta.carStereoMode));
    body.append(encodeTextFrame("TPE1", meta.artist, meta.carStereoMode));
    body.append(encodeTextFrame("TALB", meta.album, meta.carStereoMode));

    const QString yr = meta.year.trimmed().left(4);
    if (yr.size() == 4) {
        bool ok = false;
        yr.toInt(&ok);
        if (ok) {
            body.append(encodeTextFrame("TYER", yr, true));
        }
    }
    if (meta.trackNumber > 0) {
        body.append(encodeTextFrame("TRCK", QString::number(meta.trackNumber), true));
    }
    if (meta.embedArt && !meta.coverBytes.isEmpty()) {
        QString mime;
        const QByteArray prepared = prepareCoverArt(meta.coverBytes, meta.carStereoMode, &mime);
        if (!prepared.isEmpty()) {
            body.append(encodeApicFrame(prepared, mime));
        }
    }

    QByteArray header;
    header.reserve(10 + body.size());
    header.append("ID3", 3);
    header.append(static_cast<char>(0x03)); // ID3v2.3
    header.append(static_cast<char>(0x00));
    header.append(static_cast<char>(0x00));
    header.append(encodeSyncsafe32(static_cast<quint32>(body.size())));
    header.append(body);
    return header;
}

bool Id3TagWriter::rewriteFileWithTag(const QString& mp3Path, const Id3Metadata& meta, QString* errorOut) {
    QFile src(mp3Path);
    if (!src.open(QIODevice::ReadOnly)) {
        if (errorOut) *errorOut = QStringLiteral("Failed opening MP3 for tagging: %1").arg(src.errorString());
        return false;
    }

    const qint64 audioStart = findLeadingId3EndOffset(src);
    if (!src.seek(audioStart)) {
        if (errorOut) *errorOut = QStringLiteral("Failed seeking past existing ID3 header");
        return false;
    }

    const QByteArray tagBytes = buildTag(meta);
    const QString tmpPath = mp3Path + QStringLiteral(".tagtmp");
    QFile::remove(tmpPath);
    QFile dst(tmpPath);
    if (!dst.open(QIODevice::WriteOnly | QIODevice::Truncate)) {
        if (errorOut) *errorOut = QStringLiteral("Failed creating temp tagged MP3: %1").arg(dst.errorString());
        return false;
    }

    if (dst.write(tagBytes) != tagBytes.size()) {
        dst.close();
        QFile::remove(tmpPath);
        if (errorOut) *errorOut = QStringLiteral("Failed writing ID3v2.3 header");
        return false;
    }

    QByteArray buf;
    buf.resize(256 * 1024);
    while (!src.atEnd()) {
        const qint64 n = src.read(buf.data(), buf.size());
        if (n < 0) {
            dst.close();
            QFile::remove(tmpPath);
            if (errorOut) *errorOut = QStringLiteral("Failed reading MP3 audio payload");
            return false;
        }
        if (n == 0) break;
        if (dst.write(buf.constData(), n) != n) {
            dst.close();
            QFile::remove(tmpPath);
            if (errorOut) *errorOut = QStringLiteral("Failed writing MP3 audio payload");
            return false;
        }
    }

    dst.flush();
    dst.close();
    src.close();

    QFile::remove(mp3Path);
    if (!QFile::rename(tmpPath, mp3Path)) {
        QFile::remove(tmpPath);
        if (errorOut) *errorOut = QStringLiteral("Failed replacing MP3 with tagged file");
        return false;
    }
    return true;
}
