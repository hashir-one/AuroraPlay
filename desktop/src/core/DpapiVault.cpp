#include "core/DpapiVault.hpp"

#include <QDir>
#include <QFile>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QRandomGenerator>
#include <QSaveFile>

#ifdef Q_OS_WIN
#ifndef NOMINMAX
#define NOMINMAX
#endif
#include <windows.h>
#include <bcrypt.h>
#include <wincrypt.h>
#endif

namespace {

constexpr int kPbkdf2Rounds = 100000;
constexpr int kSaltLen = 16;
constexpr int kNonceLen = 12;
constexpr int kTagLen = 16;
constexpr int kKeyLen = 32;
constexpr const char* kBundlePrefix = "AP1:";

QByteArray randomBytes(int len) {
    QByteArray out(len, '\0');
    for (int i = 0; i < len; ++i) {
        out[i] = static_cast<char>(QRandomGenerator::system()->generate() & 0xFFu);
    }
    return out;
}

#ifdef Q_OS_WIN
bool deriveKeyPbkdf2(const QString& passphrase, const QByteArray& salt, QByteArray* keyOut, QString* errOut) {
    BCRYPT_ALG_HANDLE hAlg = nullptr;
    NTSTATUS st = BCryptOpenAlgorithmProvider(&hAlg, BCRYPT_SHA256_ALGORITHM, nullptr, BCRYPT_ALG_HANDLE_HMAC_FLAG);
    if (st != 0 || !hAlg) {
        if (errOut) *errOut = QStringLiteral("Failed opening BCrypt SHA256 provider");
        return false;
    }
    const QByteArray pwUtf8 = passphrase.toUtf8();
    QByteArray key(kKeyLen, '\0');
    st = BCryptDeriveKeyPBKDF2(
        hAlg,
        reinterpret_cast<PUCHAR>(const_cast<char*>(pwUtf8.data())), static_cast<ULONG>(pwUtf8.size()),
        reinterpret_cast<PUCHAR>(const_cast<char*>(salt.data())), static_cast<ULONG>(salt.size()),
        static_cast<ULONGLONG>(kPbkdf2Rounds),
        reinterpret_cast<PUCHAR>(key.data()), static_cast<ULONG>(key.size()),
        0);
    BCryptCloseAlgorithmProvider(hAlg, 0);
    if (st != 0) {
        if (errOut) *errOut = QStringLiteral("PBKDF2 key derivation failed");
        return false;
    }
    *keyOut = std::move(key);
    return true;
}

bool aes256GcmEncrypt(const QByteArray& key, const QByteArray& nonce, const QByteArray& plain,
                      QByteArray* cipherOut, QByteArray* tagOut, QString* errOut) {
    BCRYPT_ALG_HANDLE hAlg = nullptr;
    BCRYPT_KEY_HANDLE hKey = nullptr;
    if (BCryptOpenAlgorithmProvider(&hAlg, BCRYPT_AES_ALGORITHM, nullptr, 0) != 0) {
        if (errOut) *errOut = QStringLiteral("Failed opening AES provider");
        return false;
    }
    bool ok = false;
    do {
        if (BCryptSetProperty(hAlg, BCRYPT_CHAINING_MODE,
                              reinterpret_cast<PUCHAR>(const_cast<wchar_t*>(BCRYPT_CHAIN_MODE_GCM)),
                              sizeof(BCRYPT_CHAIN_MODE_GCM), 0) != 0) {
            if (errOut) *errOut = QStringLiteral("Failed setting AES-GCM mode");
            break;
        }
        if (BCryptGenerateSymmetricKey(hAlg, &hKey, nullptr, 0,
                                       reinterpret_cast<PUCHAR>(const_cast<char*>(key.data())),
                                       static_cast<ULONG>(key.size()), 0) != 0) {
            if (errOut) *errOut = QStringLiteral("Failed generating AES key");
            break;
        }
        QByteArray tag(kTagLen, '\0');
        QByteArray ct(plain.size(), '\0');
        BCRYPT_AUTHENTICATED_CIPHER_MODE_INFO info;
        BCRYPT_INIT_AUTH_MODE_INFO(info);
        info.pbNonce = reinterpret_cast<PUCHAR>(const_cast<char*>(nonce.data()));
        info.cbNonce = static_cast<ULONG>(nonce.size());
        info.pbTag = reinterpret_cast<PUCHAR>(tag.data());
        info.cbTag = static_cast<ULONG>(tag.size());
        ULONG written = 0;
        if (BCryptEncrypt(hKey,
                          reinterpret_cast<PUCHAR>(const_cast<char*>(plain.data())),
                          static_cast<ULONG>(plain.size()),
                          &info, nullptr, 0,
                          reinterpret_cast<PUCHAR>(ct.data()),
                          static_cast<ULONG>(ct.size()),
                          &written, 0) != 0) {
            if (errOut) *errOut = QStringLiteral("AES-GCM encryption failed");
            break;
        }
        ct.resize(static_cast<int>(written));
        *cipherOut = std::move(ct);
        *tagOut = std::move(tag);
        ok = true;
    } while (false);

    if (hKey) BCryptDestroyKey(hKey);
    BCryptCloseAlgorithmProvider(hAlg, 0);
    return ok;
}

bool aes256GcmDecrypt(const QByteArray& key, const QByteArray& nonce, const QByteArray& tag,
                      const QByteArray& cipher, QByteArray* plainOut, QString* errOut) {
    BCRYPT_ALG_HANDLE hAlg = nullptr;
    BCRYPT_KEY_HANDLE hKey = nullptr;
    if (BCryptOpenAlgorithmProvider(&hAlg, BCRYPT_AES_ALGORITHM, nullptr, 0) != 0) {
        if (errOut) *errOut = QStringLiteral("Failed opening AES provider");
        return false;
    }
    bool ok = false;
    do {
        if (BCryptSetProperty(hAlg, BCRYPT_CHAINING_MODE,
                              reinterpret_cast<PUCHAR>(const_cast<wchar_t*>(BCRYPT_CHAIN_MODE_GCM)),
                              sizeof(BCRYPT_CHAIN_MODE_GCM), 0) != 0) {
            if (errOut) *errOut = QStringLiteral("Failed setting AES-GCM mode");
            break;
        }
        if (BCryptGenerateSymmetricKey(hAlg, &hKey, nullptr, 0,
                                       reinterpret_cast<PUCHAR>(const_cast<char*>(key.data())),
                                       static_cast<ULONG>(key.size()), 0) != 0) {
            if (errOut) *errOut = QStringLiteral("Failed generating AES key");
            break;
        }
        QByteArray pt(cipher.size(), '\0');
        BCRYPT_AUTHENTICATED_CIPHER_MODE_INFO info;
        BCRYPT_INIT_AUTH_MODE_INFO(info);
        info.pbNonce = reinterpret_cast<PUCHAR>(const_cast<char*>(nonce.data()));
        info.cbNonce = static_cast<ULONG>(nonce.size());
        info.pbTag = reinterpret_cast<PUCHAR>(const_cast<char*>(tag.data()));
        info.cbTag = static_cast<ULONG>(tag.size());
        ULONG written = 0;
        if (BCryptDecrypt(hKey,
                          reinterpret_cast<PUCHAR>(const_cast<char*>(cipher.data())),
                          static_cast<ULONG>(cipher.size()),
                          &info, nullptr, 0,
                          reinterpret_cast<PUCHAR>(pt.data()),
                          static_cast<ULONG>(pt.size()),
                          &written, 0) != 0) {
            if (errOut) *errOut = QStringLiteral("Wrong passphrase or corrupted pairing code");
            break;
        }
        pt.resize(static_cast<int>(written));
        *plainOut = std::move(pt);
        ok = true;
    } while (false);

    if (hKey) BCryptDestroyKey(hKey);
    BCryptCloseAlgorithmProvider(hAlg, 0);
    return ok;
}
#endif

} // namespace

QString DpapiVault::vaultPathForDir(const QString& configDir) {
    return QDir(configDir).filePath(QStringLiteral("personal_vault.bin"));
}

bool DpapiVault::protectBytes(const QByteArray& plain, QByteArray* cipherOut, QString* errorOut) {
    if (!cipherOut) return false;
#ifdef Q_OS_WIN
    DATA_BLOB inBlob{};
    inBlob.cbData = static_cast<DWORD>(plain.size());
    inBlob.pbData = reinterpret_cast<BYTE*>(const_cast<char*>(plain.constData()));
    DATA_BLOB outBlob{};
    if (!CryptProtectData(&inBlob, L"AuroraPlayPersonalVault", nullptr, nullptr, nullptr,
                          CRYPTPROTECT_UI_FORBIDDEN, &outBlob)) {
        if (errorOut) *errorOut = QStringLiteral("Windows DPAPI CryptProtectData failed (%1)").arg(GetLastError());
        return false;
    }
    *cipherOut = QByteArray(reinterpret_cast<const char*>(outBlob.pbData), static_cast<int>(outBlob.cbData));
    LocalFree(outBlob.pbData);
    return true;
#else
    if (errorOut) *errorOut = QStringLiteral("Windows DPAPI unavailable on this platform");
    return false;
#endif
}

bool DpapiVault::unprotectBytes(const QByteArray& cipher, QByteArray* plainOut, QString* errorOut) {
    if (!plainOut) return false;
#ifdef Q_OS_WIN
    if (cipher.isEmpty()) {
        plainOut->clear();
        return true;
    }
    DATA_BLOB inBlob{};
    inBlob.cbData = static_cast<DWORD>(cipher.size());
    inBlob.pbData = reinterpret_cast<BYTE*>(const_cast<char*>(cipher.constData()));
    DATA_BLOB outBlob{};
    if (!CryptUnprotectData(&inBlob, nullptr, nullptr, nullptr, nullptr,
                            CRYPTPROTECT_UI_FORBIDDEN, &outBlob)) {
        if (errorOut) *errorOut = QStringLiteral("Windows DPAPI CryptUnprotectData failed (%1)").arg(GetLastError());
        return false;
    }
    *plainOut = QByteArray(reinterpret_cast<const char*>(outBlob.pbData), static_cast<int>(outBlob.cbData));
    LocalFree(outBlob.pbData);
    return true;
#else
    if (errorOut) *errorOut = QStringLiteral("Windows DPAPI unavailable on this platform");
    return false;
#endif
}

bool DpapiVault::saveSecrets(const QString& configDir, const Secrets& secrets, QString* errorOut) {
    QDir().mkpath(configDir);
    QJsonObject obj;
    obj.insert(QStringLiteral("api_id"), secrets.apiId);
    obj.insert(QStringLiteral("api_hash"), secrets.apiHash.trimmed());
    QJsonArray toks;
    for (const QString& t : secrets.botTokens) {
        const QString clean = t.trimmed();
        if (!clean.isEmpty()) toks.append(clean);
    }
    obj.insert(QStringLiteral("bot_tokens"), toks);
    if (!secrets.userSessionB64.trimmed().isEmpty()) {
        obj.insert(QStringLiteral("user_session_b64"), secrets.userSessionB64.trimmed());
    }

    const QByteArray plain = QJsonDocument(obj).toJson(QJsonDocument::Compact);
    QByteArray cipher;
    if (!protectBytes(plain, &cipher, errorOut)) {
        return false;
    }

    QSaveFile f(vaultPathForDir(configDir));
    if (!f.open(QIODevice::WriteOnly | QIODevice::Truncate)) {
        if (errorOut) *errorOut = QStringLiteral("Could not open vault file for writing");
        return false;
    }
    f.write(cipher);
    return f.commit();
}

bool DpapiVault::loadSecrets(const QString& configDir, Secrets* out, QString* errorOut) {
    if (!out) return false;
    *out = Secrets{};
    const QString path = vaultPathForDir(configDir);
    QFile f(path);
    if (!f.exists()) return true;
    if (!f.open(QIODevice::ReadOnly)) {
        if (errorOut) *errorOut = QStringLiteral("Could not open vault file");
        return false;
    }
    QByteArray plain;
    if (!unprotectBytes(f.readAll(), &plain, errorOut)) {
        return false;
    }
    const QJsonDocument doc = QJsonDocument::fromJson(plain);
    if (!doc.isObject()) {
        if (errorOut) *errorOut = QStringLiteral("Corrupted DPAPI vault payload");
        return false;
    }
    const QJsonObject obj = doc.object();
    out->apiId = obj.value(QStringLiteral("api_id")).toInt(0);
    out->apiHash = obj.value(QStringLiteral("api_hash")).toString().trimmed();
    for (const QJsonValue& v : obj.value(QStringLiteral("bot_tokens")).toArray()) {
        const QString clean = v.toString().trimmed();
        if (!clean.isEmpty()) out->botTokens.append(clean);
    }
    out->userSessionB64 = obj.value(QStringLiteral("user_session_b64")).toString().trimmed();
    return true;
}

bool DpapiVault::clearSecrets(const QString& configDir) {
    const QString path = vaultPathForDir(configDir);
    if (!QFile::exists(path)) return true;
    return QFile::remove(path);
}

bool DpapiVault::encryptPairingBundle(const QVariantMap& payload, const QString& passphrase,
                                      QString* codeOut, QString* errorOut) {
    if (!codeOut) return false;
    if (passphrase.size() < 6) {
        if (errorOut) *errorOut = QStringLiteral("Pairing passphrase must be at least 6 characters");
        return false;
    }
#ifdef Q_OS_WIN
    const QByteArray plain = QJsonDocument(QJsonObject::fromVariantMap(payload)).toJson(QJsonDocument::Compact);
    const QByteArray salt = randomBytes(kSaltLen);
    const QByteArray nonce = randomBytes(kNonceLen);
    QByteArray key;
    if (!deriveKeyPbkdf2(passphrase, salt, &key, errorOut)) return false;
    QByteArray ct, tag;
    if (!aes256GcmEncrypt(key, nonce, plain, &ct, &tag, errorOut)) return false;
    QByteArray blob;
    blob.reserve(kSaltLen + kNonceLen + kTagLen + ct.size());
    blob.append(salt).append(nonce).append(tag).append(ct);
    *codeOut = QString::fromLatin1(kBundlePrefix) +
               QString::fromLatin1(blob.toBase64(QByteArray::Base64UrlEncoding | QByteArray::OmitTrailingEquals));
    return true;
#else
    if (errorOut) *errorOut = QStringLiteral("Pairing encryption unavailable on this platform");
    return false;
#endif
}

bool DpapiVault::decryptPairingBundle(const QString& code, const QString& passphrase,
                                      QVariantMap* payloadOut, QString* errorOut) {
    if (!payloadOut) return false;
    const QString trimmed = code.trimmed();
    if (!trimmed.startsWith(QLatin1String(kBundlePrefix))) {
        if (errorOut) *errorOut = QStringLiteral("Invalid pairing code (must start with AP1:)");
        return false;
    }
#ifdef Q_OS_WIN
    const QByteArray blob = QByteArray::fromBase64(
        trimmed.mid(4).toLatin1(),
        QByteArray::Base64UrlEncoding | QByteArray::OmitTrailingEquals);
    if (blob.size() < kSaltLen + kNonceLen + kTagLen + 2) {
        if (errorOut) *errorOut = QStringLiteral("Pairing code is truncated or invalid");
        return false;
    }
    const QByteArray salt = blob.mid(0, kSaltLen);
    const QByteArray nonce = blob.mid(kSaltLen, kNonceLen);
    const QByteArray tag = blob.mid(kSaltLen + kNonceLen, kTagLen);
    const QByteArray ct = blob.mid(kSaltLen + kNonceLen + kTagLen);
    QByteArray key;
    if (!deriveKeyPbkdf2(passphrase, salt, &key, errorOut)) return false;
    QByteArray plain;
    if (!aes256GcmDecrypt(key, nonce, tag, ct, &plain, errorOut)) return false;
    const QJsonDocument doc = QJsonDocument::fromJson(plain);
    if (!doc.isObject()) {
        if (errorOut) *errorOut = QStringLiteral("Decrypted pairing payload is invalid JSON");
        return false;
    }
    *payloadOut = doc.object().toVariantMap();
    return true;
#else
    if (errorOut) *errorOut = QStringLiteral("Pairing decryption unavailable on this platform");
    return false;
#endif
}
