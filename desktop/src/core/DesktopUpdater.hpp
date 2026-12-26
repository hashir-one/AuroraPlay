#pragma once

#include <QNetworkAccessManager>
#include <QNetworkReply>
#include <QObject>
#include <QPointer>
#include <QSaveFile>
#include <QString>
#include <memory>

class AppConfigStore;

class DesktopUpdater : public QObject {
    Q_OBJECT
    Q_PROPERTY(QString currentVersion READ currentVersion CONSTANT)
    Q_PROPERTY(QString latestVersion READ latestVersion NOTIFY statusChanged)
    Q_PROPERTY(QString releaseNotes READ releaseNotes NOTIFY statusChanged)
    Q_PROPERTY(QString downloadUrl READ downloadUrl NOTIFY statusChanged)
    Q_PROPERTY(bool updateAvailable READ updateAvailable NOTIFY statusChanged)
    Q_PROPERTY(bool checking READ checking NOTIFY statusChanged)
    Q_PROPERTY(bool downloading READ downloading NOTIFY statusChanged)
    Q_PROPERTY(double downloadProgress READ downloadProgress NOTIFY statusChanged)
    Q_PROPERTY(QString statusMessage READ statusMessage NOTIFY statusChanged)

public:
    explicit DesktopUpdater(AppConfigStore* config, QObject* parent = nullptr);
    ~DesktopUpdater() override;

    QString currentVersion() const { return QStringLiteral(AURORAPLAY_DESKTOP_VERSION); }
    QString latestVersion() const { return m_latestVersion; }
    QString releaseNotes() const { return m_releaseNotes; }
    QString downloadUrl() const { return m_downloadUrl; }
    bool updateAvailable() const { return m_updateAvailable; }
    bool checking() const { return m_checking; }
    bool downloading() const { return m_downloading; }
    double downloadProgress() const { return m_downloadProgress; }
    QString statusMessage() const { return m_statusMessage; }

    Q_INVOKABLE void checkForUpdates();
    Q_INVOKABLE void applyFromAppInfo(const QVariantMap& info);
    Q_INVOKABLE void downloadAndInstall();

    static int compareVersions(const QString& a, const QString& b);
    static QString detectInstallerKind(const QByteArray& bytes);

signals:
    void statusChanged();
    void readyToRestartForUpdate();

private:
    AppConfigStore* m_config = nullptr;
    QNetworkAccessManager m_nam;
    QPointer<QNetworkReply> m_checkReply;
    QPointer<QNetworkReply> m_activeReply;
    std::unique_ptr<QSaveFile> m_saveFile;

    QString m_latestVersion;
    QString m_releaseNotes;
    QString m_downloadUrl;
    QString m_expectedSha256;
    QString m_downloadExpectedSha256;
    QString m_downloadVersion;
    qint64 m_expectedSize = 0;
    bool m_updateAvailable = false;
    bool m_checking = false;
    bool m_downloading = false;
    double m_downloadProgress = 0.0;
    QString m_statusMessage;
};
