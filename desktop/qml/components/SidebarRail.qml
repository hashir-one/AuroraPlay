import QtQuick
import QtQuick.Layouts
import "../theme"

// Floating Pure Liquid Glass Dock Rail
Item {
    id: rail
    property string currentPage: "home"
    property bool collapsed: false
    signal navigate(string page)

    readonly property int targetWidth: collapsed ? 76 : 234
    Layout.preferredWidth: targetWidth
    implicitWidth: targetWidth
    Behavior on Layout.preferredWidth { NumberAnimation { duration: 220; easing.type: Easing.OutCubic } }

    GlassPanel {
        anchors.fill: parent
        anchors.leftMargin: 12
        anchors.topMargin: 12
        anchors.bottomMargin: 12
        anchors.rightMargin: 2
        panelRadius: 20
        strong: true

        ColumnLayout {
            anchors.fill: parent
            anchors.margins: rail.collapsed ? 10 : 12
            spacing: 6

            Repeater {
                model: [
                    { key: "home", label: "Home", icon: "\u2302" },
                    { key: "movies", label: "Movies", icon: "\u25B6" },
                    { key: "series", label: "TV Series", icon: "\u25A3" },
                    { key: "livetv", label: "Live TV", icon: "\u25C9", showLiveDot: true },
                    { key: "mylist", label: "My List", icon: "\u2605" },
                    { key: "downloads", label: "Saved", icon: "\u2193", badgeCount: true },
                    { key: "profiles", label: "Profiles", icon: "\u25CE" },
                    { key: "settings", label: "Profile & App", icon: "\u2699" }
                ]

                delegate: Item {
                    id: navWrap
                    readonly property bool isActive: rail.currentPage === modelData.key
                    visible: modelData.key !== "livetv" || App.liveTvEnabled
                    Layout.fillWidth: true
                    height: 42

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
                            width: 22
                            height: 22

                            Canvas {
                                id: navIconCv
                                anchors.centerIn: parent
                                width: 18
                                height: 18
                                antialiasing: true
                                property string keyName: modelData.key
                                property color col: isActive ? Theme.goldBright : Theme.textSub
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
                            visible: !rail.collapsed && !!modelData.showLiveDot
                            width: 7
                            height: 7
                            radius: 4
                            color: Theme.okGreen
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
                        text: "Desktop v" + App.updater.currentVersion + " \u2022 Auto Proxy"
                        font.family: Theme.fontMono
                        font.pixelSize: 10
                        color: Theme.muted
                        elide: Text.ElideRight
                    }

                    Text {
                        visible: App.updater.updateAvailable
                        width: parent.width
                        text: "Update v" + App.updater.latestVersion + " ready \u2192"
                        font.family: Theme.fontSans
                        font.pixelSize: 11
                        font.weight: Font.Bold
                        color: Theme.goldBright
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
