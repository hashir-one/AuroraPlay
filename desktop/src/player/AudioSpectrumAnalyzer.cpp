#include "player/AudioSpectrumAnalyzer.hpp"

#include <QMetaObject>
#include <QtMath>

#include <windows.h>
#include <objbase.h>
#include <propidl.h>
#include <mmreg.h>
#include <mmdeviceapi.h>
#include <audioclient.h>
#include <audioclientactivationparams.h>

#include <algorithm>
#include <chrono>
#include <cmath>
#include <complex>
#include <cstring>
#include <vector>

namespace {

constexpr double kPi = 3.14159265358979323846;

// Standard KS GUIDs for SubFormat comparison without pulling extra initguid globals:
// IEEE_FLOAT: {00000003-0000-0010-8000-00aa00389b71}
// PCM:        {00000001-0000-0010-8000-00aa00389b71}
const GUID kSubTypeIeeeFloat = {
    0x00000003, 0x0000, 0x0010, {0x80, 0x00, 0x00, 0xAA, 0x00, 0x38, 0x9B, 0x71}
};
const GUID kSubTypePcm = {
    0x00000001, 0x0000, 0x0010, {0x80, 0x00, 0x00, 0xAA, 0x00, 0x38, 0x9B, 0x71}
};

enum class SampleEncoding {
    Unsupported = 0,
    Float32,
    Pcm16,
    Pcm24,
    Pcm32,
};

SampleEncoding detectEncoding(const WAVEFORMATEX* wfx) {
    if (!wfx || wfx->nChannels == 0 || wfx->nSamplesPerSec == 0) {
        return SampleEncoding::Unsupported;
    }
    if (wfx->wFormatTag == WAVE_FORMAT_IEEE_FLOAT && wfx->wBitsPerSample == 32) {
        return SampleEncoding::Float32;
    }
    if (wfx->wFormatTag == WAVE_FORMAT_PCM) {
        if (wfx->wBitsPerSample == 16) return SampleEncoding::Pcm16;
        if (wfx->wBitsPerSample == 24) return SampleEncoding::Pcm24;
        if (wfx->wBitsPerSample == 32) return SampleEncoding::Pcm32;
        return SampleEncoding::Unsupported;
    }
    if (wfx->wFormatTag == WAVE_FORMAT_EXTENSIBLE && wfx->cbSize >= 22) {
        const auto* ext = reinterpret_cast<const WAVEFORMATEXTENSIBLE*>(wfx);
        if (IsEqualGUID(ext->SubFormat, kSubTypeIeeeFloat) && wfx->wBitsPerSample == 32) {
            return SampleEncoding::Float32;
        }
        if (IsEqualGUID(ext->SubFormat, kSubTypePcm)) {
            if (wfx->wBitsPerSample == 16) return SampleEncoding::Pcm16;
            if (wfx->wBitsPerSample == 24) return SampleEncoding::Pcm24;
            if (wfx->wBitsPerSample == 32) return SampleEncoding::Pcm32;
        }
    }
    return SampleEncoding::Unsupported;
}

void decodeToMono(const BYTE* src,
                  UINT32 frameCount,
                  bool isSilent,
                  const WAVEFORMATEX* wfx,
                  SampleEncoding enc,
                  std::vector<float>& outMono) {
    outMono.resize(frameCount);
    if (isSilent || !src || enc == SampleEncoding::Unsupported) {
        std::fill(outMono.begin(), outMono.end(), 0.0f);
        return;
    }
    const UINT32 channels = wfx->nChannels;
    const double invCh = 1.0 / static_cast<double>(channels);
    const UINT32 stride = wfx->nBlockAlign;

    for (UINT32 f = 0; f < frameCount; ++f) {
        const BYTE* framePtr = src + f * stride;
        double sum = 0.0;
        switch (enc) {
        case SampleEncoding::Float32: {
            const auto* ch = reinterpret_cast<const float*>(framePtr);
            for (UINT32 c = 0; c < channels; ++c) {
                sum += static_cast<double>(ch[c]);
            }
            break;
        }
        case SampleEncoding::Pcm16: {
            const auto* ch = reinterpret_cast<const int16_t*>(framePtr);
            for (UINT32 c = 0; c < channels; ++c) {
                sum += static_cast<double>(ch[c]) / 32768.0;
            }
            break;
        }
        case SampleEncoding::Pcm24: {
            for (UINT32 c = 0; c < channels; ++c) {
                const BYTE* b = framePtr + c * 3;
                int32_t v = (static_cast<int32_t>(b[2]) << 24) |
                            (static_cast<int32_t>(b[1]) << 16) |
                            (static_cast<int32_t>(b[0]) << 8);
                v >>= 8;
                sum += static_cast<double>(v) / 8388608.0;
            }
            break;
        }
        case SampleEncoding::Pcm32: {
            const auto* ch = reinterpret_cast<const int32_t*>(framePtr);
            for (UINT32 c = 0; c < channels; ++c) {
                sum += static_cast<double>(ch[c]) / 2147483648.0;
            }
            break;
        }
        default:
            break;
        }
        outMono[f] = static_cast<float>(sum * invCh);
    }
}

class ProcessLoopbackCompletionHandler final : public IActivateAudioInterfaceCompletionHandler,
                                               public IAgileObject {
public:
    ProcessLoopbackCompletionHandler() : m_doneEvent(CreateEventW(nullptr, TRUE, FALSE, nullptr)) {}
    ~ProcessLoopbackCompletionHandler() {
        {
            std::lock_guard<std::mutex> lk(m_mu);
            if (m_client != nullptr) {
                m_client->Release();
                m_client = nullptr;
            }
        }
        if (m_doneEvent) {
            CloseHandle(m_doneEvent);
        }
    }

    HRESULT STDMETHODCALLTYPE QueryInterface(REFIID riid, void** ppv) override {
        if (!ppv) return E_POINTER;
        if (riid == __uuidof(IUnknown) ||
            riid == __uuidof(IActivateAudioInterfaceCompletionHandler)) {
            *ppv = static_cast<IActivateAudioInterfaceCompletionHandler*>(this);
            AddRef();
            return S_OK;
        }
        if (riid == __uuidof(IAgileObject)) {
            *ppv = static_cast<IAgileObject*>(this);
            AddRef();
            return S_OK;
        }
        *ppv = nullptr;
        return E_NOINTERFACE;
    }

    ULONG STDMETHODCALLTYPE AddRef() override { return ++m_ref; }
    ULONG STDMETHODCALLTYPE Release() override {
        const ULONG n = --m_ref;
        if (n == 0) delete this;
        return n;
    }

    HRESULT STDMETHODCALLTYPE ActivateCompleted(IActivateAudioInterfaceAsyncOperation* op) override {
        if (op) {
            HRESULT actHr = E_FAIL;
            IUnknown* unk = nullptr;
            if (SUCCEEDED(op->GetActivateResult(&actHr, &unk))) {
                IAudioClient* acquired = nullptr;
                if (SUCCEEDED(actHr) && unk) {
                    unk->QueryInterface(__uuidof(IAudioClient), reinterpret_cast<void**>(&acquired));
                }
                if (unk) unk->Release();
                std::lock_guard<std::mutex> lk(m_mu);
                m_hr = actHr;
                if (m_client) {
                    m_client->Release();
                }
                m_client = acquired;
            }
        }
        if (m_doneEvent) SetEvent(m_doneEvent);
        return S_OK;
    }

    bool waitInterruptible(DWORD timeoutMs, const std::atomic<bool>& stopRequested) const {
        if (!m_doneEvent) return false;
        DWORD elapsed = 0;
        while (elapsed < timeoutMs) {
            if (stopRequested.load()) return false;
            const DWORD slice = std::min<DWORD>(40, timeoutMs - elapsed);
            if (WaitForSingleObject(m_doneEvent, slice) == WAIT_OBJECT_0) {
                return true;
            }
            elapsed += slice;
        }
        return WaitForSingleObject(m_doneEvent, 0) == WAIT_OBJECT_0;
    }

    HRESULT resultHr() const {
        std::lock_guard<std::mutex> lk(m_mu);
        return m_hr;
    }
    IAudioClient* detachClient() {
        std::lock_guard<std::mutex> lk(m_mu);
        IAudioClient* c = m_client;
        m_client = nullptr;
        return c;
    }

private:
    std::atomic<ULONG> m_ref{1};
    HANDLE m_doneEvent = nullptr;
    mutable std::mutex m_mu;
    HRESULT m_hr = E_FAIL;
    IAudioClient* m_client = nullptr;
};

using ActivateAudioInterfaceAsyncFn = HRESULT(STDAPICALLTYPE*)(
    LPCWSTR deviceInterfacePath,
    REFIID riid,
    PROPVARIANT* activationParams,
    IActivateAudioInterfaceCompletionHandler* completionHandler,
    IActivateAudioInterfaceAsyncOperation** activationOperation);

bool tryCreateProcessLoopbackClient(IAudioClient** outClient, WAVEFORMATEX& outFormat, const std::atomic<bool>& stopRequested) {
    if (!outClient) return false;
    *outClient = nullptr;

    HMODULE mmdev = GetModuleHandleW(L"Mmdevapi.dll");
    if (!mmdev) mmdev = LoadLibraryW(L"Mmdevapi.dll");
    if (!mmdev) return false;

    auto activateFn = reinterpret_cast<ActivateAudioInterfaceAsyncFn>(
        GetProcAddress(mmdev, "ActivateAudioInterfaceAsync"));
    if (!activateFn) return false;

#ifdef VIRTUAL_AUDIO_DEVICE_PROCESS_LOOPBACK
    AUDIOCLIENT_ACTIVATION_PARAMS params = {};
    params.ActivationType = AUDIOCLIENT_ACTIVATION_TYPE_PROCESS_LOOPBACK;
    params.ProcessLoopbackParams.ProcessLoopbackMode = PROCESS_LOOPBACK_MODE_INCLUDE_TARGET_PROCESS_TREE;
    params.ProcessLoopbackParams.TargetProcessId = GetCurrentProcessId();

    PROPVARIANT prop = {};
    prop.vt = VT_BLOB;
    prop.blob.cbSize = sizeof(params);
    prop.blob.pBlobData = reinterpret_cast<BYTE*>(&params);

    auto* handler = new ProcessLoopbackCompletionHandler();
    IActivateAudioInterfaceAsyncOperation* asyncOp = nullptr;
    const HRESULT hr = activateFn(VIRTUAL_AUDIO_DEVICE_PROCESS_LOOPBACK,
                                  __uuidof(IAudioClient),
                                  &prop,
                                  handler,
                                  &asyncOp);
    if (FAILED(hr)) {
        if (asyncOp) asyncOp->Release();
        handler->Release();
        return false;
    }

    const bool done = handler->waitInterruptible(1200, stopRequested);
    IAudioClient* client = done ? handler->detachClient() : nullptr;
    const HRESULT actHr = handler->resultHr();
    if (asyncOp) asyncOp->Release();
    handler->Release();

    if (!done || FAILED(actHr) || !client) {
        if (client) client->Release();
        return false;
    }

    std::memset(&outFormat, 0, sizeof(outFormat));
    outFormat.wFormatTag = WAVE_FORMAT_IEEE_FLOAT;
    outFormat.nChannels = 2;
    outFormat.nSamplesPerSec = 48000;
    outFormat.wBitsPerSample = 32;
    outFormat.nBlockAlign = outFormat.nChannels * (outFormat.wBitsPerSample / 8);
    outFormat.nAvgBytesPerSec = outFormat.nSamplesPerSec * outFormat.nBlockAlign;

    const HRESULT initHr = client->Initialize(
        AUDCLNT_SHAREMODE_SHARED,
        AUDCLNT_STREAMFLAGS_LOOPBACK,
        400000, // 40 ms buffer
        0,
        &outFormat,
        nullptr);
    if (FAILED(initHr)) {
        client->Release();
        return false;
    }
    *outClient = client;
    return true;
#else
    return false;
#endif
}

bool tryCreateRenderEndpointLoopbackClient(IAudioClient** outClient, WAVEFORMATEX** outMixFormat) {
    if (!outClient || !outMixFormat) return false;
    *outClient = nullptr;
    *outMixFormat = nullptr;

    IMMDeviceEnumerator* enumerator = nullptr;
    HRESULT hr = CoCreateInstance(__uuidof(MMDeviceEnumerator),
                                  nullptr,
                                  CLSCTX_ALL,
                                  __uuidof(IMMDeviceEnumerator),
                                  reinterpret_cast<void**>(&enumerator));
    if (FAILED(hr) || !enumerator) return false;

    IMMDevice* device = nullptr;
    hr = enumerator->GetDefaultAudioEndpoint(eRender, eConsole, &device);
    enumerator->Release();
    if (FAILED(hr) || !device) return false;

    IAudioClient* client = nullptr;
    hr = device->Activate(__uuidof(IAudioClient), CLSCTX_ALL, nullptr, reinterpret_cast<void**>(&client));
    device->Release();
    if (FAILED(hr) || !client) return false;

    WAVEFORMATEX* mixFmt = nullptr;
    hr = client->GetMixFormat(&mixFmt);
    if (FAILED(hr) || !mixFmt) {
        if (mixFmt) CoTaskMemFree(mixFmt);
        client->Release();
        return false;
    }

    if (detectEncoding(mixFmt) == SampleEncoding::Unsupported) {
        CoTaskMemFree(mixFmt);
        client->Release();
        return false;
    }

    hr = client->Initialize(AUDCLNT_SHAREMODE_SHARED, AUDCLNT_STREAMFLAGS_LOOPBACK, 400000, 0, mixFmt, nullptr);
    if (FAILED(hr)) {
        CoTaskMemFree(mixFmt);
        client->Release();
        return false;
    }

    *outClient = client;
    *outMixFormat = mixFmt;
    return true;
}

void radix2Fft(std::vector<std::complex<double>>& buf) {
    const size_t n = buf.size();
    for (size_t i = 1, j = 0; i < n; ++i) {
        size_t bit = n >> 1;
        for (; j & bit; bit >>= 1) {
            j ^= bit;
        }
        j ^= bit;
        if (i < j) std::swap(buf[i], buf[j]);
    }

    for (size_t len = 2; len <= n; len <<= 1) {
        const double ang = -2.0 * kPi / static_cast<double>(len);
        const std::complex<double> wlen(std::cos(ang), std::sin(ang));
        for (size_t i = 0; i < n; i += len) {
            std::complex<double> w(1.0, 0.0);
            const size_t half = len >> 1;
            for (size_t j = 0; j < half; ++j) {
                const auto u = buf[i + j];
                const auto v = buf[i + j + half] * w;
                buf[i + j] = u + v;
                buf[i + j + half] = u - v;
                w *= wlen;
            }
        }
    }
}

double bandNormalizedLevel(const std::vector<double>& mag,
                           double binHz,
                           double loHz,
                           double hiHz,
                           double tiltFactor) {
    const int maxBin = static_cast<int>(mag.size()) - 1;
    if (maxBin < 2 || binHz <= 0.0) return AudioSpectrumAnalyzer::kFloorLevel;

    const int bStart = std::max(1, static_cast<int>(std::floor(loHz / binHz)));
    const int bEnd = std::min(maxBin, std::max(bStart, static_cast<int>(std::ceil(hiHz / binHz))));

    double sumSq = 0.0;
    double peak = 0.0;
    int count = 0;
    for (int b = bStart; b <= bEnd; ++b) {
        const double m = mag[b];
        sumSq += m * m;
        if (m > peak) peak = m;
        ++count;
    }
    const double rms = (count > 0) ? std::sqrt(sumSq / static_cast<double>(count)) : 0.0;
    // Blend peak & RMS, compensate music spectral tilt, and map [-82 dB .. -14 dB] -> [floor .. 1.0] to match Web AnalyserNode excursion.
    const double combined = (0.65 * peak + 0.35 * rms) * tiltFactor;
    if (combined < 1e-5) {
        return AudioSpectrumAnalyzer::kFloorLevel;
    }
    const double db = 20.0 * std::log10(combined);
    constexpr double kMinDb = -82.0;
    constexpr double kMaxDb = -14.0;
    const double norm = (db - kMinDb) / (kMaxDb - kMinDb);
    return std::clamp(norm, AudioSpectrumAnalyzer::kFloorLevel, 1.0);
}

void smoothInto(std::vector<double>& dst, const std::vector<double>& next) {
    if (dst.size() != next.size()) {
        dst = next;
        return;
    }
    for (size_t i = 0; i < next.size(); ++i) {
        // Responsive attack (0.55) with smooth AnalyserNode-matched decay (0.82).
        const double prev = dst[i];
        const double cur = next[i];
        const double blend = (cur >= prev) ? (0.45 * prev + 0.55 * cur) : (0.82 * prev + 0.18 * cur);
        dst[i] = std::clamp(blend, AudioSpectrumAnalyzer::kFloorLevel, 1.0);
    }
}

} // namespace

AudioSpectrumAnalyzer::AudioSpectrumAnalyzer(QObject* parent) : QObject(parent) {}

AudioSpectrumAnalyzer::~AudioSpectrumAnalyzer() {
    stopWorker();
}

void AudioSpectrumAnalyzer::setActive(bool active) {
    const bool prev = m_active.exchange(active);
    if (prev == active) return;

    if (active) {
        startWorker();
    } else {
        stopWorker();
        // Reset cleanly to rest floor when stopped/paused/hidden.
        std::vector<double> b10(kBandCount10, kFloorLevel);
        std::vector<double> b36(kBarCount36, kFloorLevel);
        publishLevels(b10, b36);
    }
}

QVariantList AudioSpectrumAnalyzer::bands10() const {
    QMutexLocker lock(&m_mutex);
    QVariantList out;
    out.reserve(static_cast<qsizetype>(m_bands10.size()));
    for (double v : m_bands10) out.append(v);
    return out;
}

QVariantList AudioSpectrumAnalyzer::bars36() const {
    QMutexLocker lock(&m_mutex);
    QVariantList out;
    out.reserve(static_cast<qsizetype>(m_bars36.size()));
    for (double v : m_bars36) out.append(v);
    return out;
}

void AudioSpectrumAnalyzer::decayTowardFloor(std::vector<double>& bins, double factor) {
    for (double& v : bins) {
        v = std::max(kFloorLevel, kFloorLevel + (v - kFloorLevel) * factor);
    }
}

void AudioSpectrumAnalyzer::computeSpectrumFromPcm(const float* samples,
                                                   int count,
                                                   int sampleRateHz,
                                                   std::vector<double>& smoothedBands10,
                                                   std::vector<double>& smoothedBars36) {
    if (smoothedBands10.size() != kBandCount10) smoothedBands10.assign(kBandCount10, kFloorLevel);
    if (smoothedBars36.size() != kBarCount36) smoothedBars36.assign(kBarCount36, kFloorLevel);

    if (!samples || count < 64 || sampleRateHz < 8000) {
        decayTowardFloor(smoothedBands10);
        decayTowardFloor(smoothedBars36);
        return;
    }

    const int n = kFftSize;
    const int copyCount = std::min(count, n);
    const int offset = n - copyCount;

    double mean = 0.0;
    for (int i = 0; i < copyCount; ++i) {
        mean += static_cast<double>(samples[count - copyCount + i]);
    }
    mean /= static_cast<double>(copyCount);

    std::vector<std::complex<double>> fftBuf(n, std::complex<double>(0.0, 0.0));
    double peakIn = 0.0;
    for (int i = 0; i < copyCount; ++i) {
        const int idx = offset + i;
        const double hann = 0.5 * (1.0 - std::cos((2.0 * kPi * idx) / static_cast<double>(n - 1)));
        const double s = static_cast<double>(samples[count - copyCount + i]) - mean;
        if (std::abs(s) > peakIn) peakIn = std::abs(s);
        fftBuf[idx] = std::complex<double>(s * hann, 0.0);
    }

    // Short-circuit pure silence without paying FFT cost.
    if (peakIn < 1e-5) {
        decayTowardFloor(smoothedBands10);
        decayTowardFloor(smoothedBars36);
        return;
    }

    radix2Fft(fftBuf);

    // Hann window coherent gain = 0.5 -> single-sided peak amplitude = mag / (n * 0.25)
    const int halfBins = n / 2;
    const double normScale = 1.0 / (static_cast<double>(n) * 0.25);
    std::vector<double> mag(halfBins, 0.0);
    for (int k = 1; k < halfBins; ++k) {
        mag[k] = std::abs(fftBuf[k]) * normScale;
    }

    const double binHz = static_cast<double>(sampleRateHz) / static_cast<double>(n);
    const double nyquistSafe = std::min(19500.0, sampleRateHz * 0.46);

    // Web ISO 10-band centers: 31, 62, 125, 250, 500, 1000, 2000, 4000, 8000, 16000 Hz
    static constexpr double kBandEdges[kBandCount10 + 1] = {
        20.0, 44.0, 88.0, 177.0, 355.0, 707.0, 1414.0, 2828.0, 5657.0, 11314.0, 19500.0
    };
    std::vector<double> raw10(kBandCount10, kFloorLevel);
    for (int i = 0; i < kBandCount10; ++i) {
        const double lo = kBandEdges[i];
        const double hi = std::min(kBandEdges[i + 1], nyquistSafe);
        if (hi <= lo) {
            raw10[i] = kFloorLevel;
            continue;
        }
        const double tilt = 1.0 + 0.14 * static_cast<double>(i);
        raw10[i] = bandNormalizedLevel(mag, binHz, lo, hi, tilt);
    }

    // 36 perceptual bars spanning ~42 Hz .. 15.5 kHz matching Web EqualizerPanel contour
    std::vector<double> raw36(kBarCount36, kFloorLevel);
    const double hiFreq = std::min(15500.0, nyquistSafe);
    constexpr double kLowFreq = 42.0;
    for (int i = 0; i < kBarCount36; ++i) {
        const double t0 = static_cast<double>(i) / static_cast<double>(kBarCount36);
        const double t1 = static_cast<double>(i + 1) / static_cast<double>(kBarCount36);
        const double lo = kLowFreq + (hiFreq - kLowFreq) * (t0 * t0);
        const double hi = std::max(lo + binHz, kLowFreq + (hiFreq - kLowFreq) * (t1 * t1));
        const double tilt = 1.0 + 0.72 * t0;
        raw36[i] = bandNormalizedLevel(mag, binHz, lo, hi, tilt);
    }

    // Gentle 3-tap spatial smoothing so adjacent bars form organic mountain waves like Web AnalyserNode
    std::vector<double> shaped36 = raw36;
    for (int i = 1; i + 1 < kBarCount36; ++i) {
        shaped36[i] = 0.20 * raw36[i - 1] + 0.60 * raw36[i] + 0.20 * raw36[i + 1];
    }

    smoothInto(smoothedBands10, raw10);
    smoothInto(smoothedBars36, shaped36);
}

void AudioSpectrumAnalyzer::startWorker() {
    if (m_worker.joinable()) return;
    {
        std::lock_guard<std::mutex> lk(m_stopMu);
        m_stopRequested.store(false);
    }
    m_worker = std::thread([this]() { workerLoop(); });
}

void AudioSpectrumAnalyzer::stopWorker() {
    {
        std::lock_guard<std::mutex> lk(m_stopMu);
        m_stopRequested.store(true);
    }
    m_stopCv.notify_all();
    if (m_worker.joinable()) {
        m_worker.join();
    }
}

void AudioSpectrumAnalyzer::publishLevels(const std::vector<double>& bands10,
                                          const std::vector<double>& bars36) {
    QVariantList v10;
    v10.reserve(static_cast<qsizetype>(bands10.size()));
    QVariantList v36;
    v36.reserve(static_cast<qsizetype>(bars36.size()));
    {
        QMutexLocker lock(&m_mutex);
        m_bands10 = bands10;
        m_bars36 = bars36;
    }
    for (double x : bands10) v10.append(x);
    for (double x : bars36) v36.append(x);

    QMetaObject::invokeMethod(this, [this, v10, v36]() {
        emit spectrumUpdated(v10, v36);
    }, Qt::QueuedConnection);
}

void AudioSpectrumAnalyzer::workerLoop() {
    const HRESULT comHr = CoInitializeEx(nullptr, COINIT_MULTITHREADED);

    std::vector<float> ring(kFftSize, 0.0f);
    size_t ringPos = 0;
    bool ringWrapped = false;
    std::vector<float> linearWindow(kFftSize, 0.0f);
    std::vector<float> monoChunk;
    std::vector<double> smoothed10(kBandCount10, kFloorLevel);
    std::vector<double> smoothed36(kBarCount36, kFloorLevel);

    auto sleepInterruptible = [this](int ms) {
        std::unique_lock<std::mutex> lk(m_stopMu);
        m_stopCv.wait_for(lk, std::chrono::milliseconds(ms), [this]() { return m_stopRequested.load(); });
    };

    while (!m_stopRequested.load()) {
        IAudioClient* client = nullptr;
        WAVEFORMATEX procFmt = {};
        WAVEFORMATEX* mixFmt = nullptr;
        const WAVEFORMATEX* activeFmt = nullptr;

        if (tryCreateProcessLoopbackClient(&client, procFmt, m_stopRequested)) {
            activeFmt = &procFmt;
        } else if (!m_stopRequested.load() && tryCreateRenderEndpointLoopbackClient(&client, &mixFmt)) {
            activeFmt = mixFmt;
        } else {
            // Audio endpoint unavailable/muted; keep sleeping gently without spinning.
            sleepInterruptible(180);
            continue;
        }

        const SampleEncoding enc = detectEncoding(activeFmt);
        const int sampleRateHz = static_cast<int>(activeFmt->nSamplesPerSec);

        IAudioCaptureClient* capture = nullptr;
        HRESULT hr = client->GetService(__uuidof(IAudioCaptureClient), reinterpret_cast<void**>(&capture));
        if (FAILED(hr) || !capture) {
            if (mixFmt) CoTaskMemFree(mixFmt);
            client->Release();
            sleepInterruptible(180);
            continue;
        }

        hr = client->Start();
        if (FAILED(hr)) {
            capture->Release();
            if (mixFmt) CoTaskMemFree(mixFmt);
            client->Release();
            sleepInterruptible(180);
            continue;
        }

        auto lastEmit = std::chrono::steady_clock::now();
        bool deviceBroken = false;
        bool hadAudioSinceEmit = false;

        while (!m_stopRequested.load() && !deviceBroken) {
            UINT32 packetFrames = 0;
            hr = capture->GetNextPacketSize(&packetFrames);
            if (hr == AUDCLNT_E_DEVICE_INVALIDATED) {
                deviceBroken = true;
                break;
            }
            if (FAILED(hr)) {
                deviceBroken = true;
                break;
            }

            while (packetFrames > 0 && !m_stopRequested.load()) {
                BYTE* data = nullptr;
                UINT32 framesRead = 0;
                DWORD flags = 0;
                hr = capture->GetBuffer(&data, &framesRead, &flags, nullptr, nullptr);
                if (hr == AUDCLNT_E_DEVICE_INVALIDATED) {
                    deviceBroken = true;
                    break;
                }
                if (FAILED(hr)) {
                    deviceBroken = true;
                    break;
                }

                const bool isSilent = (flags & AUDCLNT_BUFFERFLAGS_SILENT) != 0;
                decodeToMono(data, framesRead, isSilent, activeFmt, enc, monoChunk);
                capture->ReleaseBuffer(framesRead);

                for (float s : monoChunk) {
                    ring[ringPos] = s;
                    ringPos = (ringPos + 1) % kFftSize;
                    if (ringPos == 0) ringWrapped = true;
                }
                hadAudioSinceEmit = true;

                hr = capture->GetNextPacketSize(&packetFrames);
                if (hr == AUDCLNT_E_DEVICE_INVALIDATED || FAILED(hr)) {
                    deviceBroken = true;
                    break;
                }
            }

            const auto now = std::chrono::steady_clock::now();
            if (std::chrono::duration_cast<std::chrono::milliseconds>(now - lastEmit).count() >= 42) {
                lastEmit = now;
                const bool hasFrames = hadAudioSinceEmit;
                hadAudioSinceEmit = false;
                if (!hasFrames && !ringWrapped && ringPos < 64) {
                    decayTowardFloor(smoothed10);
                    decayTowardFloor(smoothed36);
                } else {
                    const int avail = ringWrapped ? kFftSize : static_cast<int>(ringPos);
                    if (ringWrapped) {
                        const size_t firstLen = kFftSize - ringPos;
                        std::memcpy(linearWindow.data(), ring.data() + ringPos, firstLen * sizeof(float));
                        if (ringPos > 0) {
                            std::memcpy(linearWindow.data() + firstLen, ring.data(), ringPos * sizeof(float));
                        }
                    } else if (avail > 0) {
                        std::memcpy(linearWindow.data(), ring.data(), static_cast<size_t>(avail) * sizeof(float));
                    }
                    if (!hasFrames) {
                        decayTowardFloor(smoothed10);
                        decayTowardFloor(smoothed36);
                    } else {
                        computeSpectrumFromPcm(linearWindow.data(), avail, sampleRateHz, smoothed10, smoothed36);
                    }
                }
                publishLevels(smoothed10, smoothed36);
            }

            sleepInterruptible(16);
        }

        client->Stop();
        capture->Release();
        if (mixFmt) CoTaskMemFree(mixFmt);
        client->Release();

        if (!m_stopRequested.load() && deviceBroken) {
            sleepInterruptible(220);
        }
    }

    if (SUCCEEDED(comHr)) {
        CoUninitialize();
    }
}
