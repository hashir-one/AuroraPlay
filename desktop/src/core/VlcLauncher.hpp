#pragma once

#include <QObject>
#include <QString>
#include <QStringList>
#include <memory>

struct VlcProbeGate;

class VlcLauncher : public QObject {
    Q_OBJECT
    Q_PROPERTY(QString vlcPath READ vlcPath NOTIFY vlcPathChanged)
    Q_PROPERTY(bool available READ available NOTIFY vlcPathChanged)

public:
    explicit VlcLauncher(QObject* parent = nullptr);
    ~VlcLauncher() override;

    QString vlcPath() const { return m_vlcPath; }
    bool available() const { return !m_vlcPath.isEmpty(); }

    Q_INVOKABLE bool openUrl(const QString& url, const QString& title = QString()) const;
    Q_INVOKABLE void refreshDetection();

    static QString detectInstalledVlc();

signals:
    void vlcPathChanged();

private:
    QString m_vlcPath;
    std::shared_ptr<VlcProbeGate> m_probeGate;
};
