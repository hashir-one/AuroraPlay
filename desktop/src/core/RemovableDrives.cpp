#include "core/RemovableDrives.hpp"

#include <QDir>
#include <QFile>
#include <QFileInfo>
#include <QStorageInfo>
#include <QVariantMap>

#ifdef Q_OS_WIN
#include <windows.h>
#endif

namespace {

bool isRemovableRoot(const QString& rootPath) {
#ifdef Q_OS_WIN
    QString native = QDir::toNativeSeparators(rootPath);
    if (!native.endsWith(QLatin1Char('\\'))) native.append(QLatin1Char('\\'));
    const UINT t = GetDriveTypeW(reinterpret_cast<LPCWSTR>(native.utf16()));
    return t == DRIVE_REMOVABLE;
#else
    Q_UNUSED(rootPath);
    return false;
#endif
}

QString existingAnchorPath(const QString& rawPath) {
    QString cur = QDir::cleanPath(rawPath.trimmed());
    if (cur.isEmpty()) return {};
    while (!cur.isEmpty()) {
        if (QFileInfo::exists(cur)) return cur;
        const QString parent = QFileInfo(cur).absolutePath();
        if (parent == cur) break;
        cur = parent;
    }
    return {};
}

bool writeHandleFlushAndRename(const QByteArray* memData, QFile* srcFile, const QString& destPath, QString* errorOut) {
    const QString destDir = QFileInfo(destPath).absolutePath();
    if (!QDir().mkpath(destDir)) {
        if (errorOut) *errorOut = QStringLiteral("Destination folder is unavailable or read-only: %1").arg(destDir);
        return false;
    }

    const qint64 expectedSize = memData ? memData->size() : srcFile->size();
    const QString partPath = destPath + QStringLiteral(".part");
    QFile::remove(partPath);

#ifdef Q_OS_WIN
    const QString nativePart = QDir::toNativeSeparators(partPath);
    HANDLE h = CreateFileW(reinterpret_cast<LPCWSTR>(nativePart.utf16()),
                           GENERIC_WRITE,
                           0,
                           nullptr,
                           CREATE_ALWAYS,
                           FILE_ATTRIBUTE_NORMAL,
                           nullptr);
    if (h == INVALID_HANDLE_VALUE) {
        if (errorOut) *errorOut = QStringLiteral("Cannot write to destination (error %1)").arg(GetLastError());
        return false;
    }

    qint64 totalWritten = 0;
    auto writeChunk = [&](const char* data, qint64 len) -> bool {
        qint64 pos = 0;
        while (pos < len) {
            const DWORD chunk = static_cast<DWORD>(qMin<qint64>(len - pos, 1024 * 1024));
            DWORD written = 0;
            if (!WriteFile(h, data + pos, chunk, &written, nullptr) || written == 0) {
                return false;
            }
            pos += written;
            totalWritten += written;
        }
        return true;
    };

    bool ok = true;
    if (memData) {
        ok = writeChunk(memData->constData(), memData->size());
    } else {
        QByteArray buf;
        buf.resize(1024 * 1024);
        while (!srcFile->atEnd()) {
            const qint64 n = srcFile->read(buf.data(), buf.size());
            if (n < 0) {
                ok = false;
                break;
            }
            if (n == 0) break;
            if (!writeChunk(buf.constData(), n)) {
                ok = false;
                break;
            }
        }
    }

    if (ok && !FlushFileBuffers(h)) {
        ok = false;
        if (errorOut) *errorOut = QStringLiteral("Failed flushing file to drive (device disconnected?)");
    }
    CloseHandle(h);
    if (!ok) {
        QFile::remove(partPath);
        if (errorOut && errorOut->isEmpty()) {
            *errorOut = QStringLiteral("Failed writing file to destination (drive full or disconnected)");
        }
        return false;
    }
#else
    QFile dst(partPath);
    if (!dst.open(QIODevice::WriteOnly | QIODevice::Truncate)) {
        if (errorOut) *errorOut = QStringLiteral("Cannot write to destination: %1").arg(dst.errorString());
        return false;
    }
    qint64 totalWritten = 0;
    if (memData) {
        totalWritten = dst.write(*memData);
    } else {
        QByteArray buf;
        buf.resize(1024 * 1024);
        while (!srcFile->atEnd()) {
            const qint64 n = srcFile->read(buf.data(), buf.size());
            if (n < 0) {
                dst.close();
                QFile::remove(partPath);
                if (errorOut) *errorOut = QStringLiteral("Failed reading staged MP3 file");
                return false;
            }
            if (n == 0) break;
            const qint64 w = dst.write(buf.constData(), n);
            if (w != n) {
                dst.close();
                QFile::remove(partPath);
                if (errorOut) *errorOut = QStringLiteral("Failed writing to destination");
                return false;
            }
            totalWritten += w;
        }
    }
    if (!dst.flush()) {
        dst.close();
        QFile::remove(partPath);
        if (errorOut) *errorOut = QStringLiteral("Failed flushing file to destination");
        return false;
    }
    dst.close();
#endif

    if (totalWritten != expectedSize || QFileInfo(partPath).size() != expectedSize) {
        QFile::remove(partPath);
        if (errorOut) *errorOut = QStringLiteral("Copied file size mismatch (drive may be full)");
        return false;
    }

    QFile::remove(destPath);
    if (!QFile::rename(partPath, destPath)) {
        QFile::remove(partPath);
        if (errorOut) *errorOut = QStringLiteral("Failed finalizing file at destination");
        return false;
    }
    return true;
}

} // namespace

QList<RemovableDrives::DriveInfo> RemovableDrives::listWritableDrives() {
    QList<DriveInfo> out;
    const auto vols = QStorageInfo::mountedVolumes();
    for (const QStorageInfo& vol : vols) {
        if (!vol.isValid() || !vol.isReady() || vol.isReadOnly()) continue;
        const QString root = QDir::cleanPath(vol.rootPath());
        if (root.isEmpty()) continue;
        DriveInfo di;
        di.rootPath = root;
        di.label = vol.name().trimmed();
        if (di.label.isEmpty()) {
            di.label = isRemovableRoot(root) ? QStringLiteral("USB Drive") : QStringLiteral("Local Disk");
        }
        di.fsType = QString::fromLatin1(vol.fileSystemType()).trimmed().toUpper();
        di.freeBytes = qMax<qint64>(0, vol.bytesAvailable());
        di.totalBytes = qMax<qint64>(0, vol.bytesTotal());
        di.isRemovable = isRemovableRoot(root);
        out.append(di);
    }
    return out;
}

QVariantList RemovableDrives::listRemovableDrivesAsVariant() {
    QVariantList out;
    const QList<DriveInfo> all = listWritableDrives();
    for (const DriveInfo& di : all) {
        if (!di.isRemovable) continue;
        QVariantMap m;
        m.insert(QStringLiteral("root_path"), di.rootPath);
        m.insert(QStringLiteral("label"), di.label);
        m.insert(QStringLiteral("fs_type"), di.fsType);
        m.insert(QStringLiteral("free_bytes"), static_cast<double>(di.freeBytes));
        m.insert(QStringLiteral("total_bytes"), static_cast<double>(di.totalBytes));
        m.insert(QStringLiteral("is_removable"), true);
        out.append(m);
    }
    return out;
}

RemovableDrives::DriveInfo RemovableDrives::infoForPath(const QString& path) {
    DriveInfo di;
    const QString anchor = existingAnchorPath(path);
    if (anchor.isEmpty()) return di;
    const QStorageInfo vol(anchor);
    if (!vol.isValid() || !vol.isReady()) return di;
    di.rootPath = QDir::cleanPath(vol.rootPath());
    di.label = vol.name().trimmed();
    di.fsType = QString::fromLatin1(vol.fileSystemType()).trimmed().toUpper();
    di.freeBytes = qMax<qint64>(0, vol.bytesAvailable());
    di.totalBytes = qMax<qint64>(0, vol.bytesTotal());
    di.isRemovable = isRemovableRoot(di.rootPath);
    return di;
}

qint64 RemovableDrives::freeBytesForPath(const QString& path) {
    const DriveInfo di = infoForPath(path);
    return di.rootPath.isEmpty() ? -1 : di.freeBytes;
}

bool RemovableDrives::isPathWritableNow(const QString& path) {
    const QString anchor = existingAnchorPath(path);
    if (anchor.isEmpty()) return false;
    const QStorageInfo vol(anchor);
    return vol.isValid() && vol.isReady() && !vol.isReadOnly();
}

bool RemovableDrives::safeCopyAndFlush(const QString& srcPath, const QString& destPath, QString* errorOut) {
    QFile src(srcPath);
    if (!src.open(QIODevice::ReadOnly)) {
        if (errorOut) *errorOut = QStringLiteral("Failed opening staged MP3: %1").arg(src.errorString());
        return false;
    }
    const bool ok = writeHandleFlushAndRename(nullptr, &src, destPath, errorOut);
    src.close();
    return ok;
}

bool RemovableDrives::writeBytesAndFlush(const QByteArray& bytes, const QString& destPath, QString* errorOut) {
    return writeHandleFlushAndRename(&bytes, nullptr, destPath, errorOut);
}
