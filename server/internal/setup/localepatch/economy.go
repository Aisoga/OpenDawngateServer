package localepatch

// The skin economy's text (ECON9). The main menu's Waypoints icon in the top bar has the tooltip
// ^FE_MM!0x0fd84001, "Waypoints can be purchased with real money.": on a server, Waypoints are earned by playing
// games and spent on shaper and ward skins in the Collection, so the line says that. The other lines of the table
// (0x0fd84000 "Get more Waypoints!", 0x0fd84002 the Destiny tooltip) stay as the game has them.

// FEMainMenu is the main menu's table (FNV-1 of fe_mm).
const FEMainMenu = 0x5D39BDBB

// WaypointsTooltip is the Waypoints icon's tooltip line.
const WaypointsTooltip = 0x0FD84001

// MainMenuLines are FE_MM's: the Waypoints icon's tooltip.
var MainMenuLines = map[uint32]string{
	WaypointsTooltip: "Waypoints are earned by playing. Spend them on skins in the Collection.",
}
