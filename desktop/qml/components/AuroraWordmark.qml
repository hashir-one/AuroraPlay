import QtQuick
import "../theme"

// Dual-tone brand typography ("Aurora · Play") matching Android AuroraPlayWordmark
Row {
    id: wordmark
    property int fontSize: 18
    property real letterSpacing: 0.4
    property bool forceLight: false

    spacing: 0

    Text {
        text: "Aurora"
        font.family: Theme.fontSans
        font.pixelSize: wordmark.fontSize
        font.weight: Font.ExtraBold
        font.letterSpacing: wordmark.letterSpacing
        color: wordmark.forceLight ? "#FAF7F0" : Theme.text
        anchors.verticalCenter: parent.verticalCenter
    }

    Text {
        text: " \u00b7 "
        font.family: Theme.fontSans
        font.pixelSize: wordmark.fontSize
        font.weight: Font.Black
        font.letterSpacing: wordmark.letterSpacing
        color: Theme.goldBright
        anchors.verticalCenter: parent.verticalCenter
    }

    Text {
        text: "Play"
        font.family: Theme.fontSans
        font.pixelSize: wordmark.fontSize
        font.weight: Font.ExtraBold
        font.letterSpacing: wordmark.letterSpacing
        color: Theme.goldBright
        anchors.verticalCenter: parent.verticalCenter
    }
}
