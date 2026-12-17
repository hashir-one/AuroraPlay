import QtQuick
import QtQuick.Controls
import QtQuick.Layouts
import "../theme"

// Floating Pure Liquid Glass Dock Rail with semantic groups & collapsed hover tooltips
Item {
    id: rail
    property string currentPage: "home"
    property bool collapsed: false
    property bool userCollapsed: false
    signal navigate(string page)
    signal toggleCollapsedRequested()

    readonly property int targetWidth: collapsed ? 74 : 226
    Layout.preferredWidth: targetWidth
    implicitWidth: targetWidth
    Behavior on Layout.preferredWidth { NumberAnimation { duration: 220; easing.type: Easing.OutCubic } }

    GlassPanel {
        anchors.fill: parent
        anchors.leftMargin: 12
        anchors.topMargin: 10
        anchors.bottomMargin: 12
        anchors.rightMargin: 2
        panelRadius: 20
        strong: true

        ColumnLayout {
            anchors.fill: parent
            anchors.margins: rail.collapsed ? 10 : 12
            spacing: 4

            // Sidebar collapse/expand header strip
            RowLayout {
                Layout.fillWidth: true
                Layout.preferredHeight: 28
                spacing: 6

                Text {
                    visible: !rail.collapsed
                    Layout.fillWidth: true
                    Layout.leftMargin: 8
                    text: "DISCOVER"
                    font.family: Theme.fontMono
                    font.pixelSize: 10
                    font.weight: Font.Bold
                    font.letterSpacing: 1.1
                    color: Theme.muted
                }

                Item { visible: rail.collapsed; Layout.fillWidth: true }

                Rectangle {
                    implicitWidth: 26
                    implicitHeight: 26
                    Layout.preferredWidth: 26
                    Layout.preferredHeight: 26
                    radius: 8
                    color: collapseMouse.containsMouse ? Theme.glassHover : Theme.glass
                    border.width: 1
                    border.color: collapseMouse.containsMouse ? Theme.borderGold : Theme.borderSoft

                    AuroraIcon {
                        anchors.centerIn: parent
                        name: rail.collapsed ? "chevron_right" : "chevron_left"
                        iconSize: 13
                        color: collapseMouse.containsMouse ? Theme.goldBright : Theme.textSub
                    }

                    MouseArea {
                        id: collapseMouse
                        anchors.fill: parent
                        hoverEnabled: true
                        cursorShape: Qt.PointingHandCursor
                        onClicked: rail.toggleCollapsedRequested()
                    }
                }

                Item { visible: rail.collapsed; Layout.fillWidth: true }
            }

            Repeater {
                model: [
                    { key: "home", label: "Home", section: "" },
                    { key: "movies", label: "Movies", section: "" },
                    { key: "series", label: "TV Series", section: "" },
                    { key: "livetv", label: "Live TV", section: "", showLiveDot: true },
                    { key: "music", label: "Aurora Music", section: "", showMusicLive: true },
                    { key: "mylist", label: "My List", section: "YOUR VAULT", myListBadge: true },
                    { key: "downloads", label: "Saved", section: "", badgeCount: true },
                    { key: "profiles", label: "Profiles", section: "ACCOUNT" },
                    { key: "settings", label: "Profile & App", section: "" }
                ]

                delegate: ColumnLayout {
                    id: navGroup
                    readonly property bool isActive: rail.currentPage === modelData.key
                    visible: (modelData.key !== "livetv" || App.liveTvEnabled) && (modelData.key !== "music" || App.musicEnabled)
                    Layout.fillWidth: true
                    spacing: 4

                    // Semantic section divider & label
                    Item {
                        visible: modelData.section !== ""
                        Layout.fillWidth: true
                        Layout.preferredHeight: rail.collapsed ? 10 : 24

                        Rectangle {
                            anchors.left: parent.left
                            anchors.right: parent.right
                            anchors.top: parent.top
                            anchors.topMargin: 4
                            height: 1
                            color: Theme.borderSoft
                        }

                        Text {
                            visible: !rail.collapsed
                            anchors.left: parent.left
                            anchors.leftMargin: 8
                            anchors.bottom: parent.bottom
                            anchors.bottomMargin: 2
                            text: modelData.section
                            font.family: Theme.fontMono
                            font.pixelSize: 10
                            font.weight: Font.Bold
                            font.letterSpacing: 1.1
                            color: Theme.muted
                        }
                    }

                    Item {
                        id: navWrap
                        Layout.fillWidth: true
                        implicitHeight: 40
                        Layout.preferredHeight: 40

                        Rectangle {
                        anchors.fill: parent
                        radius: 13
                        border.width: 1
                        border.color: isActive ? Theme.borderGold : (navMouse.containsMouse ? Theme.border : "transparent")
                        Behavior on border.color { ColorAnimation { duration: 150 } }

                        gradient: Gradient {
                            GradientStop {
                                position: 0.0
                                color: isActive
                                       ? (Theme.dark ? Qt.rgba(0.83, 0.69, 0.22, 0.26) : Qt.rgba(1.0, 0.96, 0.80, 0.90))
                                       : (navMouse.containsMouse ? Theme.glassHover : "transparent")
                            }
                            GradientStop {
                                position: 1.0
                                color: isActive
                                       ? (Theme.dark ? Qt.rgba(0.46, 0.35, 0.08, 0.18) : Qt.rgba(0.96, 0.89, 0.68, 0.64))
                                       : (navMouse.containsMouse ? Theme.glass : "transparent")
                            }
                        }

                        // Subtle specular lip when active
                        Rectangle {
                            visible: isActive
                            anchors.left: parent.left
                            anchors.right: parent.right
                            anchors.top: parent.top
                            anchors.leftMargin: 10
                            anchors.rightMargin: 10
                            anchors.topMargin: 1
                            height: 1
                            color: Qt.rgba(1, 1, 1, Theme.dark ? 0.42 : 0.96)
                        }

                        // Left vertical gold active bar
                        Rectangle {
                            visible: isActive && !rail.collapsed
                            width: 3
                            height: 18
                            radius: 2
                            anchors.left: parent.left
                            anchors.leftMargin: 4
                            anchors.verticalCenter: parent.verticalCenter
                            color: Theme.goldBright
                        }
                    }

                    RowLayout {
                        anchors.fill: parent
                        anchors.leftMargin: rail.collapsed ? 0 : 14
                        anchors.rightMargin: rail.collapsed ? 0 : 10
                        spacing: 10

                        Item {
                            Layout.alignment: Qt.AlignVCenter
                            Layout.fillWidth: rail.collapsed
                            implicitWidth: 22
                            implicitHeight: 22
                            Layout.preferredWidth: 22
                            Layout.preferredHeight: 22

                            Canvas {
                                id: navIconCv
                                anchors.centerIn: parent
                                width: 18
                                height: 18
                                antialiasing: true
                                property string keyName: modelData.key
                                property color col: (isActive || (!!modelData.showMusicLive && App.music.playing)) ? Theme.goldBright : Theme.textSub
                                scale: isActive ? 1.08 : 1.0
                                Behavior on scale { NumberAnimation { duration: 150; easing.type: Easing.OutBack } }
                                onColChanged: requestPaint()
                                onKeyNameChanged: requestPaint()
                                onPaint: {
                                    var ctx = getContext("2d");
                                    ctx.clearRect(0, 0, width, height);
                                    ctx.strokeStyle = col;
                                    ctx.fillStyle = col;
                                    ctx.lineWidth = 1.7;
                                    ctx.lineCap = "round";
                                    ctx.lineJoin = "round";
                                    if (keyName === "home") {
                                        ctx.beginPath();
                                        ctx.moveTo(2.5, 8.5);
                                        ctx.lineTo(9, 3);
                                        ctx.lineTo(15.5, 8.5);
                                        ctx.moveTo(4.2, 7.5);
                                        ctx.lineTo(4.2, 15);
                                        ctx.lineTo(13.8, 15);
                                        ctx.lineTo(13.8, 7.5);
                                        ctx.stroke();
                                    } else if (keyName === "movies") {
                                        ctx.beginPath();
                                        ctx.roundedRect(2.5, 3.5, 13, 11, 2.5, 2.5);
                                        ctx.stroke();
                                        ctx.beginPath();
                                        ctx.moveTo(7.4, 6.2);
                                        ctx.lineTo(11.8, 9);
                                        ctx.lineTo(7.4, 11.8);
                                        ctx.closePath();
                                        ctx.fill();
                                    } else if (keyName === "series") {
                                        ctx.beginPath();
                                        ctx.roundedRect(2.5, 4.5, 13, 9.5, 2, 2);
                                        ctx.moveTo(6, 16);
                                        ctx.lineTo(12, 16);
                                        ctx.moveTo(6.5, 2.2);
                                        ctx.lineTo(9, 4.5);
                                        ctx.lineTo(11.5, 2.2);
                                        ctx.stroke();
                                    } else if (keyName === "livetv") {
                                        ctx.beginPath();
                                        ctx.arc(9, 9, 2.4, 0, Math.PI * 2);
                                        ctx.fill();
                                        ctx.beginPath();
                                        ctx.arc(9, 9, 5.2, -0.8, 0.8);
                                        ctx.stroke();
                                        ctx.beginPath();
                                        ctx.arc(9, 9, 5.2, Math.PI - 0.8, Math.PI + 0.8);
                                        ctx.stroke();
                                        ctx.beginPath();
                                        ctx.arc(9, 9, 7.8, -0.75, 0.75);
                                        ctx.stroke();
                                        ctx.beginPath();
                                        ctx.arc(9, 9, 7.8, Math.PI - 0.75, Math.PI + 0.75);
                                        ctx.stroke();
                                    } else if (keyName === "music") {
                                        ctx.beginPath();
                                        ctx.arc(5.3, 13.3, 2.1, 0, Math.PI * 2);
                                        ctx.fill();
                                        ctx.beginPath();
                                        ctx.arc(12.7, 11.7, 2.1, 0, Math.PI * 2);
                                        ctx.fill();
                                        ctx.beginPath();
                                        ctx.moveTo(7.1, 13.0);
                                        ctx.lineTo(7.1, 4.4);
                                        ctx.lineTo(14.5, 3.0);
                                        ctx.lineTo(14.5, 11.4);
                                        ctx.moveTo(7.1, 6.8);
                                        ctx.lineTo(14.5, 5.4);
                                        ctx.stroke();
                                    } else if (keyName === "mylist") {
                                        ctx.beginPath();
                                        ctx.moveTo(5, 3);
                                        ctx.lineTo(13, 3);
                                        ctx.lineTo(13, 15.2);
                                        ctx.lineTo(9, 12.2);
                                        ctx.lineTo(5, 15.2);
                                        ctx.closePath();
                                        ctx.stroke();
                                    } else if (keyName === "downloads") {
                                        ctx.beginPath();
                                        ctx.moveTo(9, 3);
                                        ctx.lineTo(9, 12);
                                        ctx.moveTo(5.5, 8.8);
                                        ctx.lineTo(9, 12.4);
                                        ctx.lineTo(12.5, 8.8);
                                        ctx.moveTo(3.5, 15);
                                        ctx.lineTo(14.5, 15);
                                        ctx.stroke();
                                    } else if (keyName === "profiles") {
                                        ctx.beginPath();
                                        ctx.arc(9, 6.2, 2.8, 0, Math.PI * 2);
                                        ctx.stroke();
                                        ctx.beginPath();
                                        ctx.arc(9, 15.5, 5.2, Math.PI + 0.35, -0.35);
                                        ctx.stroke();
                                    } else {
                                        ctx.beginPath();
                                        ctx.arc(9, 9, 2.7, 0, Math.PI * 2);
                                        ctx.stroke();
                                        ctx.beginPath();
                                        ctx.arc(9, 9, 6.2, 0, Math.PI * 2);
                                        ctx.stroke();
                                    }
                                }
                            }
                        }

                        Text {
                            visible: !rail.collapsed
                            Layout.fillWidth: true
                            text: modelData.label
                            font.family: Theme.fontSans
                            font.pixelSize: 13
                            font.weight: isActive ? Font.Bold : Font.Medium
                            color: isActive ? Theme.text : Theme.textSub
                            elide: Text.ElideRight
                        }

                        Rectangle {
                            visible: !rail.collapsed && !!modelData.showMusicLive && App.music.playing
                            radius: 8
                            implicitWidth: playLiveRow.implicitWidth + 12
                            implicitHeight: 20
                            Layout.preferredHeight: 20
                            Layout.preferredWidth: implicitWidth
                            color: Qt.rgba(0.83, 0.69, 0.22, Theme.dark ? 0.16 : 0.14)
                            border.width: 1
                            border.color: Theme.borderGold
                            Row {
                                id: playLiveRow
                                anchors.centerIn: parent
                                spacing: 4
                                EqBarsIndicator {
                                    anchors.verticalCenter: parent.verticalCenter
                                    active: App.music.playing
                                    barWidth: 2.2
                                    barHeight: 10
                                    barSpacing: 1.8
                                    barColor: Theme.goldBright
                                }
                                Text {
                                    anchors.verticalCenter: parent.verticalCenter
                                    text: "LIVE"
                                    font.family: Theme.fontMono
                                    font.pixelSize: 9
                                    font.weight: Font.Bold
                                    color: Theme.goldBright
                                }
                            }
                        }

                        Rectangle {
                            visible: !rail.collapsed && !!modelData.showLiveDot
                            implicitWidth: 7
                            implicitHeight: 7
                            Layout.preferredWidth: 7
                            Layout.preferredHeight: 7
                            radius: 4
                            color: Theme.okGreen
                        }

                        Rectangle {
                            visible: !rail.collapsed && !!modelData.myListBadge && App.myList.length > 0
                            radius: 8
                            Layout.preferredHeight: 18
                            Layout.preferredWidth: Math.max(20, mlTxt.implicitWidth + 10)
                            color: Theme.glass
                            border.width: 1
                            border.color: Theme.borderSoft
                            Text {
                                id: mlTxt
                                anchors.centerIn: parent
                                text: String(App.myList.length)
                                font.family: Theme.fontMono
                                font.pixelSize: 10
                                font.weight: Font.Bold
                                color: Theme.muted
                            }
                        }

                        Rectangle {
                            visible: !!modelData.badgeCount && App.downloads.activeCount > 0
                            radius: 9
                            Layout.preferredHeight: 18
                            Layout.preferredWidth: Math.max(18, cntTxt.implicitWidth + 10)
                            gradient: Gradient {
                                GradientStop { position: 0.0; color: Theme.ctaStart }
                                GradientStop { position: 1.0; color: Theme.ctaEnd }
                            }

                            Text {
                                id: cntTxt
                                anchors.centerIn: parent
                                text: String(App.downloads.activeCount)
                                font.family: Theme.fontMono
                                font.pixelSize: 10
                                font.weight: Font.Bold
                                color: Theme.ctaInk
                            }
                        }
                    }

                    MouseArea {
                        id: navMouse
                        anchors.fill: parent
                        hoverEnabled: true
                        cursorShape: Qt.PointingHandCursor
                        onClicked: rail.navigate(modelData.key)
                    }

                    ToolTip.visible: rail.collapsed && navMouse.containsMouse
                    ToolTip.delay: 250
                    ToolTip.text: modelData.label
                }
            }
            }

            Item { Layout.fillHeight: true }

            // Read-only Aurora Engine & OTA card (locked to oracle.hxdev.in like Android)
            GlassPanel {
                visible: !rail.collapsed
                Layout.fillWidth: true
                Layout.preferredHeight: App.updater.updateAvailable ? 84 : 62
                panelRadius: 14
                highlighted: cardHover.containsMouse
                accentRim: App.updater.updateAvailable

                Column {
                    anchors.fill: parent
                    anchors.margins: 10
                    spacing: 4

                    Row {
                        spacing: 6
                        Rectangle {
                            width: 7
                            height: 7
                            radius: 4
                            color: Theme.okGreen
                            anchors.verticalCenter: parent.verticalCenter
                        }
                        Text {
                            text: "Aurora Engine Live"
                            font.family: Theme.fontSans
                            font.pixelSize: 12
                            font.weight: Font.Bold
                            color: Theme.text
                        }
                    }

                    Text {
                        width: parent.width
                        text: "Desktop v" + App.updater.currentVersion + " \u2022 " + (App.clusterWorkers > 0 ? (App.clusterWorkers + " Bots Ready") : "Auto Proxy")
                        font.family: Theme.fontMono
                        font.pixelSize: 10
                        color: Theme.muted
                        elide: Text.ElideRight
                    }

                    Row {
                        visible: App.updater.updateAvailable
                        spacing: 4
                        AuroraIcon {
                            anchors.verticalCenter: parent.verticalCenter
                            name: "arrow_right"
                            iconSize: 11
                            color: Theme.goldBright
                        }
                        Text {
                            anchors.verticalCenter: parent.verticalCenter
                            text: "Update v" + App.updater.latestVersion + " ready"
                            font.family: Theme.fontSans
                            font.pixelSize: 11
                            font.weight: Font.Bold
                            color: Theme.goldBright
                        }
                    }
                }

                MouseArea {
                    id: cardHover
                    anchors.fill: parent
                    hoverEnabled: true
                    cursorShape: Qt.PointingHandCursor
                    onClicked: rail.navigate("settings")
                }
            }
        }
    }
}
