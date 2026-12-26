#pragma once

#include <QList>
#include <QMutex>
#include <QObject>
#include <QVariantList>
#include <atomic>
#include <condition_variable>
#include <mutex>
#include <thread>
#include <vector>

// Captures live played audio via Windows WASAPI Loopback (preferring Win11 per-process
// loopback and cleanly falling back to default render endpoint loopback on Win10) and runs
// a 2048-point Hann-windowed Radix-2 FFT to publish real-time 10-band ISO and 36-bar spectrum data.
class AudioSpectrumAnalyzer : public QObject {
    Q_OBJECT

public:
    static constexpr int kFftSize = 2048;
    static constexpr int kBandCount10 = 10;
    static constexpr int kBarCount36 = 36;
    static constexpr double kFloorLevel = 0.08;

    explicit AudioSpectrumAnalyzer(QObject* parent = nullptr);
    ~AudioSpectrumAnalyzer() override;

    bool active() const { return m_active.load(); }
    void setActive(bool active);

    QVariantList bands10() const;
    QVariantList bars36() const;

    // Pure unit-testable DSP projection from mono PCM frames at sampleRateHz.
    static void computeSpectrumFromPcm(const float* samples,
                                       int count,
                                       int sampleRateHz,
                                       std::vector<double>& smoothedBands10,
                                       std::vector<double>& smoothedBars36);

    static void decayTowardFloor(std::vector<double>& bins, double factor = 0.80);

signals:
    void spectrumUpdated(const QVariantList& bands10, const QVariantList& bars36);

private:
    void startWorker();
    void stopWorker();
    void workerLoop();
    void publishLevels(const std::vector<double>& bands10, const std::vector<double>& bars36);

    std::atomic<bool> m_active{false};
    std::atomic<bool> m_stopRequested{false};
    std::mutex m_stopMu;
    std::condition_variable m_stopCv;
    std::thread m_worker;

    mutable QMutex m_mutex;
    std::vector<double> m_bands10 = std::vector<double>(kBandCount10, kFloorLevel);
    std::vector<double> m_bars36 = std::vector<double>(kBarCount36, kFloorLevel);
};
