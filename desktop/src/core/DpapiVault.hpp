#pragma once

#include <QByteArray>
#include <QString>
#include <QStringList>
#include <QVariantMap>

// Encrypts sensitive Personal Channel Bridge secrets (bot tokens, optional API hash)
// at rest using Windows DPAPI (CryptProtectData / CryptUnprotectData, user-scoped).
// Bot tokens NEVER upload to the AuroraPlay server.
class DpapiVault {
public:
    struct Secrets {
        int apiId = 0;
        QString apiHash;
        QStringList botTokens;
        QString userSessionB64; // Optional opt-in local Telegram session (NEVER uploaded or placed in AP1: bundles)
    };

    static QString vaultPathForDir(const QString& configDir);

    static bool protectBytes(const QByteArray& plain, QByteArray* cipherOut, QString* errorOut = nullptr);
    static bool unprotectBytes(const QByteArray& cipher, QByteArray* plainOut, QString* errorOut = nullptr);

    static bool saveSecrets(const QString& configDir, const Secrets& secrets, QString* errorOut = nullptr);
    static bool loadSecrets(const QString& configDir, Secrets* out, QString* errorOut = nullptr);
    static bool clearSecrets(const QString& configDir);

    // Portable passphrase-encrypted pairing bundle ("AP1:<b64url(salt16|nonce12|tag16|ct)>")
    // using Windows BCrypt PBKDF2-HMAC-SHA256 (100,000 rounds) + AES-256-GCM.
    static bool encryptPairingBundle(const QVariantMap& payload, const QString& passphrase,
                                     QString* codeOut, QString* errorOut = nullptr);
    static bool decryptPairingBundle(const QString& code, const QString& passphrase,
                                     QVariantMap* payloadOut, QString* errorOut = nullptr);
};
