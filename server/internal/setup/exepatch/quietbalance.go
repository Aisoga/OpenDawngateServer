package exepatch

// The client's own Waypoints notification out (Options.NoQuietBalance leaves it in). When a balance comes in that is
// higher than the last one, EcommerceManager_CommitProfile (0x00AB7EA0) posts the message 0x3D0A90A2 {old Waypoints, old
// Destiny, new Waypoints, new Destiny}, and LobbyState_HandleMessage (0x00546A40), if the old Waypoints aren't 0 and are
// below the new ones, shows "Waypoints balance has increased. New balance: N". It can't say where they came from; the
// server's notifications do (blaze's waypointnotes.go and waypointgifts.go), so the client's would only repeat them.
//
// The function's last branch: cmp eax, ecx; jbe 0x00547364 (its common end) at 0x00547267. The jbe becomes nop; jmp to
// the same place: its displacement counts from the same byte, so only 0F 86 -> 90 E9 changes. Nothing else jumps past it
// into the notification's code. The balances themselves stay: the top bar and the store redraw on another message
// (0x989321AA), posted before this one.
const quietBalanceSite = 0x00547267

var (
	quietBalanceOrig = mustHex("3bc1" + "0f86f5000000") // cmp eax, ecx; jbe 0x00547364
	quietBalanceNew  = mustHex("3bc1" + "90" + "e9f5000000")
)
