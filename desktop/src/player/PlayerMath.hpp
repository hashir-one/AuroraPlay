#pragma once

#include <QtGlobal>

namespace PlayerMath {

// Computes an exact clamped cumulative seek target (e.g. +10s -> +20s -> +30s across rapid key/button taps).
inline double computeCumulativeSeekTarget(double currentPosSec,
                                          double pendingTargetSec,
                                          qint64 elapsedSinceLastSeekMs,
                                          double deltaSec,
                                          double durationSec,
                                          qint64 windowMs = 850) {
    const bool continueChain = (elapsedSinceLastSeekMs >= 0) &&
                               (elapsedSinceLastSeekMs <= windowMs) &&
                               (pendingTargetSec >= 0.0);
    const double basePos = continueChain ? pendingTargetSec : qMax(0.0, currentPosSec);
    const double rawTarget = basePos + deltaSec;
    if (durationSec > 0.0) {
        return qBound(0.0, rawTarget, durationSec);
    }
    return qMax(0.0, rawTarget);
}

inline double clampBrightnessPercent(double uiPercent) {
    return qBound(10.0, uiPercent, 150.0);
}

// Maps UI 10%..150% brightness (100% nominal) to mpv OpenGL equalizer "brightness" (-67.5..+30.0).
inline double mapBrightnessToMpv(double uiPercent) {
    const double p = clampBrightnessPercent(uiPercent);
    return (p <= 100.0) ? ((p - 100.0) * 0.75) : ((p - 100.0) * 0.60);
}

} // namespace PlayerMath
