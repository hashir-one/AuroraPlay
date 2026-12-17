import QtQuick
import "../theme"

Item {
    id: specRoot
    // Real-time normalized spectrum magnitudes [0.08 .. 1.0] computed by AudioSpectrumAnalyzer (WASAPI FFT).
    property var levels: []
    property bool eqEnabled: false
    property bool deepBassActive: false
    property bool playing: false
    property int barCount: 36

    implicitHeight: 68
    implicitWidth: 340

    readonly property int effectiveBars: Math.max(1, specRoot.barCount)
    readonly property real gapPx: Math.max(2, Math.min(4, Math.round(width / 120)))
    readonly property real barW: Math.max(3, (width - gapPx * (effectiveBars - 1)) / effectiveBars)
    readonly property real chartH: Math.max(16, height)

    // Exact Web EqualizerPanel gradient anchored across full canvas height:
    //   0.00 (bottom): #B5891D -> rgb(0.7098, 0.5373, 0.1137)
    //   0.55 (mid):    #DFC053 -> rgb(0.8745, 0.7529, 0.3255)
    //   1.00 (top):    #38BDF8 -> rgb(0.2196, 0.7412, 0.9725)
    function sampleWebGradient(hRatio) {
        var r = Math.max(0.0, Math.min(1.0, hRatio));
        if (r <= 0.55) {
            var tLow = r / 0.55;
            return Qt.rgba(
                0.7098 + (0.8745 - 0.7098) * tLow,
                0.5373 + (0.7529 - 0.5373) * tLow,
                0.1137 + (0.3255 - 0.1137) * tLow,
                1.0
            );
        }
        var tHigh = (r - 0.55) / 0.45;
        return Qt.rgba(
            0.8745 + (0.2196 - 0.8745) * tHigh,
            0.7529 + (0.7412 - 0.7529) * tHigh,
            0.3255 + (0.9725 - 0.3255) * tHigh,
            1.0
        );
    }

    Row {
        id: specRow
        anchors.horizontalCenter: parent.horizontalCenter
        anchors.top: parent.top
        height: specRoot.chartH
        spacing: specRoot.gapPx

        Repeater {
            model: specRoot.effectiveBars
            delegate: Item {
                width: specRoot.barW
                height: specRoot.chartH

                readonly property real level: {
                    if (!specRoot.playing || !specRoot.levels || index >= specRoot.levels.length) {
                        return 0.08;
                    }
                    var v = Number(specRoot.levels[index]);
                    return isNaN(v) ? 0.08 : Math.max(0.08, Math.min(1.0, v));
                }

                Rectangle {
                    id: barRect
                    anchors.bottom: parent.bottom
                    width: parent.width
                    height: Math.max(4, Math.round(parent.level * (specRoot.chartH - 2)))
                    readonly property real heightRatio: Math.max(0.04, Math.min(1.0, height / Math.max(1, specRoot.chartH)))
                    radius: Math.max(1.5, Math.min(3.5, width * 0.46))
                    opacity: specRoot.playing ? 0.96 : 0.42
                    antialiasing: true

                    Behavior on height {
                        NumberAnimation { duration: 48; easing.type: Easing.OutQuad }
                    }

                    gradient: Gradient {
                        GradientStop {
                            position: 0.0
                            color: specRoot.sampleWebGradient(barRect.heightRatio)
                        }
                        GradientStop {
                            position: barRect.heightRatio > 0.55
                                      ? Math.max(0.02, Math.min(0.98, 1.0 - (0.55 / barRect.heightRatio)))
                                      : 0.5
                            color: barRect.heightRatio > 0.55
                                   ? "#DFC053"
                                   : specRoot.sampleWebGradient(barRect.heightRatio * 0.5)
                        }
                        GradientStop {
                            position: 1.0
                            color: "#B5891D"
                        }
                    }
                }
            }
        }
    }
}
