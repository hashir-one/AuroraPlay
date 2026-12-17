import QtQuick
import QtQuick.Layouts
import "../theme"

// Horizontal shelf with optional mouse-friendly left/right scroll steppers
ColumnLayout {
    id: shelf
    property string title: ""
    property var items: []
    property string actionLabel: ""
    signal actionClicked()
    signal openTitle(var titleObj)
    signal quickPlay(var titleObj)

    visible: (items || []).length > 0
    Layout.fillWidth: true
    spacing: 12

    RowLayout {
        Layout.fillWidth: true
        spacing: 10

        Text {
            text: shelf.title
            font.family: Theme.fontSans
            font.pixelSize: 19
            font.weight: Font.Black
            color: Theme.text
        }

        Item { Layout.fillWidth: true }

        Row {
            visible: list.contentWidth > list.width + 4
            spacing: 4

            GoldButton {
                iconName: "chevron_left"
                iconOnly: true
                variant: "glass"
                compact: true
                enabledBtn: list.contentX > 2
                onClicked: list.scrollBy(-Math.max(380, Math.round(list.width * 0.72)))
            }

            GoldButton {
                iconName: "chevron_right"
                iconOnly: true
                variant: "glass"
                compact: true
                enabledBtn: list.contentX < (list.contentWidth - list.width - 2)
                onClicked: list.scrollBy(Math.max(380, Math.round(list.width * 0.72)))
            }
        }

        GoldButton {
            visible: shelf.actionLabel !== ""
            text: shelf.actionLabel
            variant: "glass"
            compact: true
            onClicked: shelf.actionClicked()
        }
    }

    ListView {
        id: list
        Layout.fillWidth: true
        Layout.preferredHeight: 322
        orientation: ListView.Horizontal
        spacing: 14
        clip: true
        cacheBuffer: 960
        boundsBehavior: Flickable.StopAtBounds
        model: shelf.items

        function scrollBy(dx) {
            var maxX = Math.max(0, contentWidth - width);
            var target = Math.max(0, Math.min(maxX, contentX + dx));
            scrollXAnim.stop();
            scrollXAnim.to = target;
            scrollXAnim.start();
        }

        NumberAnimation {
            id: scrollXAnim
            target: list
            property: "contentX"
            duration: 240
            easing.type: Easing.OutCubic
        }

        delegate: PosterCard {
            hoverEnabled: !list.moving && !scrollXAnim.running
            itemData: modelData
            onOpenDetail: function(t) { shelf.openTitle(t); }
            onQuickPlay: function(t) { shelf.quickPlay(t); }
        }
    }
}
