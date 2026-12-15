import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import "../theme"

Item {
    id: modal
    signal closeRequested()
    signal titleSelected(var titleObj)

    visible: false
    anchors.fill: parent
    z: 90

    property real modalScale: 0.94
    property real modalOpacity: 0.0

    function openModal() {
        visible = true;
        modalScale = 0.94;
        modalOpacity = 0.0;
        openAnim.restart();
        searchField.text = "";
        searchField.forceActiveFocus();
    }

    function closeModal() {
        visible = false;
        modal.closeRequested();
    }

    ParallelAnimation {
        id: openAnim
        NumberAnimation { target: modal; property: "modalOpacity"; to: 1.0; duration: 180; easing.type: Easing.OutCubic }
        NumberAnimation { target: modal; property: "modalScale"; to: 1.0; duration: 220; easing.type: Easing.OutBack }
    }

    Rectangle {
        anchors.fill: parent
        opacity: modal.modalOpacity
        color: Theme.dark ? Qt.rgba(0, 0, 0, 0.74) : Qt.rgba(0.07, 0.09, 0.16, 0.36)

        MouseArea {
            anchors.fill: parent
            onClicked: modal.closeModal()
        }
    }

    GlassPanel {
        anchors.horizontalCenter: parent.horizontalCenter
        anchors.top: parent.top
        anchors.topMargin: 82
        width: Math.min(650, parent.width - 48)
        height: Math.min(486, Math.max(152, col.implicitHeight + 24))
        panelRadius: 20
        strong: true
        accentRim: true
        scale: modal.modalScale
        opacity: modal.modalOpacity

        MouseArea { anchors.fill: parent }

        ColumnLayout {
            id: col
            anchors.fill: parent
            anchors.margins: 16
            spacing: 12

            RowLayout {
                Layout.fillWidth: true
                spacing: 10

                Canvas {
                    width: 17
                    height: 17
                    antialiasing: true
                    property color col: Theme.goldBright
                    onColChanged: requestPaint()
                    onPaint: {
                        var ctx = getContext("2d");
                        ctx.clearRect(0, 0, width, height);
                        ctx.strokeStyle = col;
                        ctx.lineWidth = 2.0;
                        ctx.lineCap = "round";
                        ctx.beginPath();
                        ctx.arc(7.2, 7.2, 4.8, 0, Math.PI * 2);
                        ctx.stroke();
                        ctx.beginPath();
                        ctx.moveTo(10.8, 10.8);
                        ctx.lineTo(15.2, 15.2);
                        ctx.stroke();
                    }
                }

                TextField {
                    id: searchField
                    Layout.fillWidth: true
                    placeholderText: "Search movies, series, 4K titles..."
                    font.family: Theme.fontSans
                    font.pixelSize: 15
                    color: Theme.text
                    placeholderTextColor: Theme.muted
                    background: Item {}
                    selectByMouse: true
                    Keys.onEscapePressed: modal.closeModal()
                    onTextChanged: searchTimer.restart()
                    onAccepted: App.searchCatalog(text, "", "", 20, 0, false)
                }

                GoldButton {
                    text: "Esc"
                    variant: "glass"
                    compact: true
                    onClicked: modal.closeModal()
                }
            }

            Rectangle {
                Layout.fillWidth: true
                height: 1
                color: Theme.borderSoft
            }

            ListView {
                Layout.fillWidth: true
                Layout.preferredHeight: Math.min(340, contentHeight)
                clip: true
                spacing: 6
                model: App.catalogItems

                delegate: Rectangle {
                    width: ListView.view.width
                    height: 58
                    radius: 12
                    color: resMouse.containsMouse ? Theme.glassHover : Theme.glass
                    border.width: 1
                    border.color: resMouse.containsMouse ? Theme.borderGold : Theme.borderSoft
                    Behavior on color { ColorAnimation { duration: 120 } }

                    RowLayout {
                        anchors.fill: parent
                        anchors.margins: 8
                        spacing: 10

                        Rectangle {
                            width: 34
                            height: 44
                            radius: 7
                            color: Theme.dark ? "#171821" : "#E6E1D6"
                            clip: true

                            Image {
                                anchors.fill: parent
                                source: App.thumbSource(modelData.card_image || "")
                                fillMode: Image.PreserveAspectCrop
                                asynchronous: true
                                sourceSize.width: 96
                                sourceSize.height: 144
                            }
                        }

                        Column {
                            Layout.fillWidth: true
                            spacing: 2

                            Text {
                                width: parent.width
                                text: modelData.title || ""
                                font.family: Theme.fontSans
                                font.pixelSize: 14
                                font.weight: Font.Bold
                                color: Theme.text
                                elide: Text.ElideRight
                            }

                            Text {
                                width: parent.width
                                text: (modelData.media_type === "series" ? "TV Series" : "Movie") +
                                      (modelData.year > 0 ? " \u2022 " + modelData.year : "") +
                                      (modelData.best_quality_label ? " \u2022 " + modelData.best_quality_label : "")
                                font.family: Theme.fontSans
                                font.pixelSize: 12
                                color: Theme.muted
                                elide: Text.ElideRight
                            }
                        }

                        Text {
                            text: "Open \u2192"
                            font.family: Theme.fontSans
                            font.pixelSize: 12
                            font.weight: Font.Bold
                            color: Theme.goldBright
                        }
                    }

                    MouseArea {
                        id: resMouse
                        anchors.fill: parent
                        hoverEnabled: true
                        cursorShape: Qt.PointingHandCursor
                        onClicked: {
                            modal.closeModal();
                            modal.titleSelected(modelData);
                        }
                    }
                }
            }
        }
    }

    Timer {
        id: searchTimer
        interval: 240
        onTriggered: {
            if (searchField.text.trim().length > 0) {
                App.searchCatalog(searchField.text.trim(), "", "", 20, 0, false);
            }
        }
    }
}
