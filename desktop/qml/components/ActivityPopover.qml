import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import "../theme"

Item {
    id: pop
    property bool isOpen: false
    property bool inTheater: false
    signal closeRequested()
    signal openDownloads()
    signal openSettings()
    signal openParty()
    signal switchMirror()

    anchors.fill: parent
    visible: isOpen
    z: Theme.layerPopover

    readonly property var topActiveTask: {
        var m = App.downloads ? App.downloads.tasksModel : null;
        if (!m || m.rowCount() === 0) return null;
        for (var i = 0; i < m.rowCount(); ++i) {
            var idx = m.index(i, 0);
            var st = String(m.data(idx, Qt.UserRole + 7) || "");
            if (st === "downloading") {
                return {
                    title: String(m.data(idx, Qt.UserRole + 2) || m.data(idx, Qt.UserRole + 3) || "Download"),
                    progress: Number(m.data(idx, Qt.UserRole + 10) || 0)
                };
            }
        }
        return null;
    }

    MouseArea {
        anchors.fill: parent
        acceptedButtons: Qt.AllButtons
        onClicked: pop.closeRequested()
    }

    GlassPanel {
        id: card
        anchors.top: parent.top
        anchors.right: parent.right
        anchors.topMargin: 56
        anchors.rightMargin: 108
        width: 304
        height: bodyCol.implicitHeight + 28
        panelRadius: 16
        elevation: "floating"
        accentRim: true

        MouseArea { anchors.fill: parent }

        ColumnLayout {
            id: bodyCol
            anchors.left: parent.left
            anchors.right: parent.right
            anchors.top: parent.top
            anchors.margins: 14
            spacing: 10

            RowLayout {
                Layout.fillWidth: true
                Text {
                    text: "SYSTEM & ACTIVITY"
                    font.family: Theme.fontMono
                    font.pixelSize: 10
                    font.weight: Font.Bold
                    font.letterSpacing: 1.0
                    color: Theme.goldBright
                    Layout.fillWidth: true
                }
                Text {
                    text: "v" + App.updater.currentVersion
                    font.family: Theme.fontMono
                    font.pixelSize: 10
                    color: Theme.muted
                }
            }

            // Cluster Engine Summary
            GlassPanel {
                Layout.fillWidth: true
                Layout.preferredHeight: engRow.implicitHeight + 20
                panelRadius: 12
                elevation: "tonal"

                ColumnLayout {
                    id: engRow
                    anchors.left: parent.left
                    anchors.right: parent.right
                    anchors.top: parent.top
                    anchors.margins: 10
                    spacing: 4

                    RowLayout {
                        Layout.fillWidth: true
                        spacing: 6
                        Rectangle {
                            width: 7
                            height: 7
                            radius: 4
                            color: App.clusterWorkers > 0 ? Theme.okGreen : Theme.warnAmber
                        }
                        Text {
                            text: "Cluster Engine"
                            font.family: Theme.fontSans
                            font.pixelSize: 12
                            font.weight: Font.Bold
                            color: Theme.text
                            Layout.fillWidth: true
                        }
                        Text {
                            text: App.clusterWorkers > 0 ? (App.clusterWorkers + " Bots Ready") : "Auto Proxy"
                            font.family: Theme.fontMono
                            font.pixelSize: 10
                            font.weight: Font.Bold
                            color: App.clusterWorkers > 0 ? Theme.okGreen : Theme.goldBright
                        }
                    }

                    RowLayout {
                        Layout.fillWidth: true
                        Text {
                            text: App.clusterNodes.length + " mirror node(s) \u2022 " +
                                  (App.multiServerMode === "turbo" ? "All-Nodes Turbo"
                                   : (App.multiServerMode === "single" ? "Single Node" : "Balanced"))
                            font.family: Theme.fontMono
                            font.pixelSize: 10
                            color: Theme.muted
                            Layout.fillWidth: true
                            elide: Text.ElideRight
                        }
                        Text {
                            visible: pop.inTheater && !App.currentPlayback.is_live && !App.currentPlayback.is_offline
                            text: "Switch"
                            font.family: Theme.fontSans
                            font.pixelSize: 11
                            font.weight: Font.Bold
                            color: Theme.goldBright
                            MouseArea {
                                anchors.fill: parent
                                cursorShape: Qt.PointingHandCursor
                                onClicked: {
                                    pop.closeRequested();
                                    pop.switchMirror();
                                }
                            }
                        }
                    }
                }
            }

            // Downloads Summary
            GlassPanel {
                Layout.fillWidth: true
                Layout.preferredHeight: dlCol.implicitHeight + 20
                panelRadius: 12
                elevation: "tonal"
                highlighted: dlHover.containsMouse

                MouseArea {
                    id: dlHover
                    anchors.fill: parent
                    hoverEnabled: true
                    cursorShape: Qt.PointingHandCursor
                    onClicked: {
                        pop.closeRequested();
                        pop.openDownloads();
                    }
                }

                ColumnLayout {
                    id: dlCol
                    anchors.left: parent.left
                    anchors.right: parent.right
                    anchors.top: parent.top
                    anchors.margins: 10
                    spacing: 5

                    RowLayout {
                        Layout.fillWidth: true
                        Text {
                            text: "Downloads"
                            font.family: Theme.fontSans
                            font.pixelSize: 12
                            font.weight: Font.Bold
                            color: Theme.text
                            Layout.fillWidth: true
                        }
                        Text {
                            text: App.downloads.activeCount > 0
                                  ? (App.downloads.activeCount + " Active")
                                  : (App.downloads.completedCount + " Ready")
                            font.family: Theme.fontMono
                            font.pixelSize: 10
                            font.weight: Font.Bold
                            color: App.downloads.activeCount > 0 ? Theme.goldBright : Theme.muted
                        }
                    }

                    Text {
                        Layout.fillWidth: true
                        text: App.downloads.completedCount + " offline \u2022 " + App.formatBytes(App.downloads.offlineBytes) + " \u2022 Open Saved Vault"
                        font.family: Theme.fontMono
                        font.pixelSize: 10
                        color: Theme.muted
                        elide: Text.ElideRight
                    }
                }
            }

            // Active Watch Party Quick Summary
            GlassPanel {
                visible: !!(App.sync && App.sync.partyActive)
                Layout.fillWidth: true
                Layout.preferredHeight: partyCol.implicitHeight + 20
                panelRadius: 12
                elevation: "tonal"
                accentRim: true

                ColumnLayout {
                    id: partyCol
                    anchors.left: parent.left
                    anchors.right: parent.right
                    anchors.top: parent.top
                    anchors.margins: 10
                    spacing: 6

                    RowLayout {
                        Layout.fillWidth: true
                        Text {
                            text: "ROOM " + (App.sync ? App.sync.partyCode : "")
                            font.family: Theme.fontMono
                            font.pixelSize: 11
                            font.weight: Font.Bold
                            color: Theme.okGreen
                            Layout.fillWidth: true
                        }
                        Text {
                            text: (App.sync ? App.sync.partyMembers : 0) + " watching"
                            font.family: Theme.fontSans
                            font.pixelSize: 11
                            color: Theme.textSub
                        }
                    }

                    RowLayout {
                        Layout.fillWidth: true
                        spacing: 6
                        GoldButton {
                            text: "Open Party"
                            variant: "ghost"
                            compact: true
                            Layout.fillWidth: true
                            onClicked: {
                                pop.closeRequested();
                                pop.openParty();
                            }
                        }
                        GoldButton {
                            text: "Leave"
                            variant: "danger"
                            compact: true
                            onClicked: {
                                if (App.sync) App.sync.leaveWatchParty();
                                pop.closeRequested();
                            }
                        }
                    }
                }
            }

            // OTA Update Card
            RowLayout {
                Layout.fillWidth: true
                spacing: 8

                Text {
                    text: App.updater.updateAvailable
                          ? ("Update v" + App.updater.latestVersion + " available")
                          : "Desktop app is up to date"
                    font.family: Theme.fontSans
                    font.pixelSize: 11
                    font.weight: App.updater.updateAvailable ? Font.Bold : Font.Normal
                    color: App.updater.updateAvailable ? Theme.goldBright : Theme.muted
                    Layout.fillWidth: true
                    elide: Text.ElideRight
                }

                GoldButton {
                    visible: App.updater.updateAvailable
                    text: App.updater.downloading ? "Installing..." : "Update"
                    compact: true
                    enabledBtn: !App.updater.downloading
                    onClicked: {
                        App.updater.downloadAndInstall();
                        pop.closeRequested();
                    }
                }

                Text {
                    visible: !App.updater.updateAvailable
                    text: "Settings"
                    font.family: Theme.fontSans
                    font.pixelSize: 11
                    font.weight: Font.SemiBold
                    color: Theme.textSub
                    MouseArea {
                        anchors.fill: parent
                        cursorShape: Qt.PointingHandCursor
                        onClicked: {
                            pop.closeRequested();
                            pop.openSettings();
                        }
                    }
                }
            }
        }
    }
}
