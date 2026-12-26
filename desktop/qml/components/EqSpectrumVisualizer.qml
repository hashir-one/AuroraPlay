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
    readonly property bool isLive: specRoot.playing && specRoot.visible && Qt.application.state === Qt.ApplicationActive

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
                    if (!specRoot.isLive || !specRoot.levels || index >= specRoot.levels.length) {
                        return 0.08;
                    }
                    var v = Number(specRoot.levels[index]);
                    return isNaN(v) ? 0.08 : Math.max(0.08, Math.min(1.0, v));
                }

                // Static full-height gradient clipped by rising container (zero per-frame JS color/gradient churn)
                Item {
                    anchors.bottom: parent.bottom
                    width: parent.width
                    height: Math.max(4, Math.round(parent.level * (specRoot.chartH - 2)))
                    clip: true
                    opacity: specRoot.playing ? 0.96 : 0.42

                    Rectangle {
                        anchors.bottom: parent.bottom
                        width: parent.width
                        height: specRoot.chartH
                        radius: Math.max(1.5, Math.min(3.5, width * 0.46))
                        antialiasing: true
                        gradient: Gradient {
                            GradientStop { position: 0.0; color: "#38BDF8" }
                            GradientStop { position: 0.45; color: "#DFC053" }
                            GradientStop { position: 1.0; color: "#B5891D" }
                        }
                    }
                }
            }
        }
    }
}
