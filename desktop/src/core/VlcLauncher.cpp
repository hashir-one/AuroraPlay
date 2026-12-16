#include "core/VlcLauncher.hpp"

#include <QFile>
#include <QMetaObject>
#include <QPointer>
#include <QProcess>
#include <QSettings>
#include <QThreadPool>

VlcLauncher::VlcLauncher(QObject* parent) : QObject(parent) {
    // Run disk/registry VLC probe off the startup critical path
    QPointer<VlcLauncher> guard(this);
    QThreadPool::globalInstance()->start([guard]() {
        const QString detected = detectInstalledVlc();
        if (!guard) return;
        QMetaObject::invokeMethod(guard, [guard, detected]() {
            if (!guard || guard->m_vlcPath == detected) return;
            guard->m_vlcPath = detected;
            emit guard->vlcPathChanged();
        }, Qt::QueuedConnection);
    });
}

void VlcLauncher::refreshDetection() {
    const QString detected = detectInstalledVlc();
    if (m_vlcPath != detected) {
        m_vlcPath = detected;
        emit vlcPathChanged();
    }
}

QString VlcLauncher::detectInstalledVlc() {
#ifdef Q_OS_WIN
    const QStringList candidates = {
        QStringLiteral("C:/Program Files/VideoLAN/VLC/vlc.exe"),
        QStringLiteral("C:/Program Files (x86)/VideoLAN/VLC/vlc.exe"),
    };
    for (const QString& p : candidates) {
        if (QFile::exists(p)) return p;
    }
    const QSettings reg(QStringLiteral("HKEY_LOCAL_MACHINE\\SOFTWARE\\VideoLAN\\VLC"), QSettings::NativeFormat);
    const QString regPath = reg.value(QStringLiteral(".")).toString().trimmed();
    if (!regPath.isEmpty() && QFile::exists(regPath)) {
        return regPath;
    }
#endif
    return {};
}

bool VlcLauncher::openUrl(const QString& url, const QString& title) const {
    if (m_vlcPath.isEmpty() || url.trimmed().isEmpty()) {
        return false;
    }
    QStringList args;
    if (!title.trimmed().isEmpty()) {
        args << QStringLiteral("--meta-title=%1").arg(title.trimmed());
    }
    args << url.trimmed();
    return QProcess::startDetached(m_vlcPath, args);
}
