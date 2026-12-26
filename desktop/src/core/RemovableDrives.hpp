#pragma once

#include <QByteArray>
#include <QList>
#include <QString>
#include <QVariantList>

class RemovableDrives {
public:
    struct DriveInfo {
        QString rootPath;
        QString label;
        QString fsType;
        qint64 freeBytes = 0;
        qint64 totalBytes = 0;
        bool isRemovable = false;
    };

    static QList<DriveInfo> listWritableDrives();
    static QVariantList listRemovableDrivesAsVariant();
    static DriveInfo infoForPath(const QString& path);
    static qint64 freeBytesForPath(const QString& path);
    static bool isPathWritableNow(const QString& path);
    static bool safeCopyAndFlush(const QString& srcPath, const QString& destPath, QString* errorOut = nullptr);
    static bool writeBytesAndFlush(const QByteArray& bytes, const QString& destPath, QString* errorOut = nullptr);
};
