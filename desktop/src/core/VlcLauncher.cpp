#include "core/VlcLauncher.hpp"

#include <QFile>
#include <QFileInfo>
#include <QMetaObject>
#include <QMutex>
#include <QMutexLocker>
#include <QProcess>
#include <QSettings>
#include <QThreadPool>

struct VlcProbeGate {
    QMutex mu;
    VlcLauncher* target = nullptr;
    bool alive = true;
};

VlcLauncher::VlcLauncher(QObject* parent)
    : QObject(parent),
      m_probeGate(std::make_shared<VlcProbeGate>()) {
    m_probeGate->target = this;
    // Run disk/registry VLC probe off the startup critical path
    auto gate = m_probeGate;
    QThreadPool::globalInstance()->start([gate]() {
        const QString detected = detectInstalledVlc();
        if (!gate) return;
        QMutexLocker lk(&gate->mu);
        if (!gate->alive || !gate->target) return;
        VlcLauncher* self = gate->target;
        QMetaObject::invokeMethod(self, [gate, detected]() {
            QMutexLocker lk2(&gate->mu);
            if (!gate->alive || !gate->target) return;
            if (gate->target->m_vlcPath == detected) return;
            gate->target->m_vlcPath = detected;
            emit gate->target->vlcPathChanged();
        }, Qt::QueuedConnection);
    });
}

VlcLauncher::~VlcLauncher() {
    if (m_probeGate) {
        QMutexLocker lk(&m_probeGate->mu);
        m_probeGate->alive = false;
        m_probeGate->target = nullptr;
    }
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
        if (QFileInfo(p).isFile()) return p;
    }
    const QSettings reg(QStringLiteral("HKEY_LOCAL_MACHINE\\SOFTWARE\\VideoLAN\\VLC"), QSettings::NativeFormat);
    const QString regPath = reg.value(QStringLiteral(".")).toString().trimmed();
    if (!regPath.isEmpty() && QFileInfo(regPath).isFile()) {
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
