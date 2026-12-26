pragma Singleton
import QtQuick

QtObject {
    id: theme

    property bool dark: App ? App.isDark : false

    // Warm Ivory Frosted Pearl (home.html light) vs Smoked Obsidian (home.html dark / Android)
    readonly property color bg: dark ? "#050507" : "#F4F1EA"
    readonly property color bgElev: dark ? Qt.rgba(0.07, 0.08, 0.11, 0.84) : Qt.rgba(1.0, 1.0, 1.0, 0.62)

    // Multi-stop Liquid Glass gradient surfaces
    readonly property color glassTop: dark ? Qt.rgba(0.085, 0.095, 0.14, 0.58) : Qt.rgba(1.0, 1.0, 1.0, 0.58)
    readonly property color glassBot: dark ? Qt.rgba(0.04, 0.045, 0.07, 0.74) : Qt.rgba(0.97, 0.96, 0.93, 0.36)
    readonly property color glassStrongTop: dark ? Qt.rgba(0.11, 0.125, 0.18, 0.78) : Qt.rgba(1.0, 1.0, 1.0, 0.72)
    readonly property color glassStrongBot: dark ? Qt.rgba(0.055, 0.06, 0.09, 0.88) : Qt.rgba(0.975, 0.965, 0.94, 0.52)

    readonly property color glass: dark ? Qt.rgba(1.0, 1.0, 1.0, 0.065) : Qt.rgba(1.0, 1.0, 1.0, 0.44)
    readonly property color glassStrong: dark ? Qt.rgba(0.09, 0.10, 0.14, 0.84) : Qt.rgba(1.0, 1.0, 1.0, 0.70)
    readonly property color glassHover: dark ? Qt.rgba(1.0, 1.0, 1.0, 0.14) : Qt.rgba(1.0, 1.0, 1.0, 0.86)
    readonly property color railBg: dark ? Qt.rgba(0.06, 0.065, 0.095, 0.72) : Qt.rgba(1.0, 0.995, 0.985, 0.62)

    readonly property color glossDomeTop: dark ? Qt.rgba(1.0, 1.0, 1.0, 0.15) : Qt.rgba(1.0, 1.0, 1.0, 0.84)
    readonly property color glossDomeMid: dark ? Qt.rgba(1.0, 1.0, 1.0, 0.03) : Qt.rgba(1.0, 1.0, 1.0, 0.18)

    readonly property color meshLine: dark ? Qt.rgba(1.0, 1.0, 1.0, 0.032) : Qt.rgba(0.06, 0.09, 0.16, 0.036)
    readonly property color auraGold: dark ? Qt.rgba(0.83, 0.69, 0.22, 0.30) : Qt.rgba(0.84, 0.68, 0.20, 0.42)
    readonly property color auraChampagne: dark ? Qt.rgba(0.96, 0.87, 0.54, 0.18) : Qt.rgba(0.96, 0.86, 0.50, 0.34)
    readonly property color auraCyan: dark ? Qt.rgba(0.22, 0.74, 0.97, 0.22) : Qt.rgba(0.22, 0.74, 0.97, 0.24)
    readonly property color auraEmerald: dark ? Qt.rgba(0.20, 0.83, 0.60, 0.16) : Qt.rgba(0.20, 0.83, 0.60, 0.18)

    readonly property color border: dark ? Qt.rgba(1.0, 1.0, 1.0, 0.16) : Qt.rgba(1.0, 1.0, 1.0, 0.76)
    readonly property color borderSoft: dark ? Qt.rgba(1.0, 1.0, 1.0, 0.08) : Qt.rgba(0.06, 0.09, 0.16, 0.08)
    readonly property color specular: dark ? Qt.rgba(1.0, 1.0, 1.0, 0.28) : Qt.rgba(1.0, 1.0, 1.0, 0.98)
    readonly property color borderGold: dark ? Qt.rgba(0.85, 0.71, 0.24, 0.54) : Qt.rgba(0.76, 0.56, 0.10, 0.48)

    readonly property color text: dark ? "#F8FAFC" : "#111827"
    readonly property color textSub: dark ? "#CBD5E1" : "#334155"
    readonly property color muted: dark ? "#94A3B8" : "#5B6779"

    readonly property color gold: dark ? "#D4AF37" : "#C69622"
    readonly property color goldBright: dark ? "#FAE39C" : "#966A08"
    readonly property color goldDeep: dark ? "#967016" : "#7A5607"
    readonly property color ctaStart: "#FBE8A6"
    readonly property color ctaMid: "#DFC053"
    readonly property color ctaEnd: "#B5891D"
    readonly property color ctaInk: "#141005"

    readonly property color okGreen: dark ? "#22C55E" : "#16A34A"
    readonly property color okBg: dark ? Qt.rgba(0.13, 0.77, 0.37, 0.16) : Qt.rgba(0.09, 0.64, 0.29, 0.12)
    readonly property color warnAmber: dark ? "#F59E0B" : "#D97706"
    readonly property color dangerRed: dark ? "#F87171" : "#DC2626"
    readonly property color shadowColor: dark ? Qt.rgba(0, 0, 0, 0.62) : Qt.rgba(0.07, 0.09, 0.16, 0.09)

    // Calm tonal surface tokens (avoid nested 1px bordered boxes)
    readonly property color surfaceTonal: dark ? Qt.rgba(1.0, 1.0, 1.0, 0.048) : Qt.rgba(0.06, 0.09, 0.16, 0.042)
    readonly property color surfaceTonalHover: dark ? Qt.rgba(1.0, 1.0, 1.0, 0.092) : Qt.rgba(0.06, 0.09, 0.16, 0.078)
    readonly property color surfaceTonalActive: dark ? Qt.rgba(0.83, 0.69, 0.22, 0.16) : Qt.rgba(0.78, 0.59, 0.13, 0.13)
    readonly property color dividerSubtle: dark ? Qt.rgba(1.0, 1.0, 1.0, 0.065) : Qt.rgba(0.06, 0.09, 0.16, 0.080)

    // Persistent-for-session visual density preferences (toggled from Settings & Catalog)
    property bool showAmbientMesh: false
    property string cardDensity: "standard" // "compact" | "standard" | "cozy"

    // Fixed z-index layer scale across window overlays
    readonly property int layerBase: 0
    readonly property int layerChrome: 20
    readonly property int layerPopover: 65
    readonly property int layerModal: 90
    readonly property int layerHandoff: 95
    readonly property int layerToast: 100

    readonly property string fontSans: "Segoe UI Variable, Segoe UI, Inter, sans-serif"
    readonly property string fontMono: "Cascadia Mono, Consolas, monospace"
}
