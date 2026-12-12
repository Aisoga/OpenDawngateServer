package exepatch

// The default skin in the Collection's row of skins (Options.NoSkinRow leaves it out). A shaper's and a skin's details
// draw a row of the shaper's skins, which CollectionUI_GetShaperOverviewData (0x0041E5C0) fills from the shaper Noun's
// list of skins, the default first. It drops every skin without a store offer (the null tests at 0x0041F54B and
// 0x0041F703), and it takes the default's offer from Collection_IsOwned's second result, which build 854 fills for perks
// and gems only (a shaper is always owned), so EcommerceManager_FindOfferByKey is asked for key 0 and answers null: the
// default is always dropped. (Every other skin asks EcommerceManager_GetBestOffer.)
//
// Patched, the default needs no offer: its "offer" is Collection_IsOwned's answer. Owned (1) is what a shaper always
// is, and the code for an owned skin (0x0041F6C9 on) only tests the offer against null, never reads it; not owned is 0,
// the null that drops the entry as shipped. So the entry comes without a lock, price or buy button, whatever the server
// sells. The 29 bytes from 0x0041F342, right after the call and the two stores of its al:
//
//	movzx eax, al          ; (mov eax,[esp+0x1c]: the second result) the offer: 1 owned, 0 not
//	add esp, 0xc           ; as shipped: the three pushed arguments
//	mov edi, [esp+0x7c]    ; as shipped: the store
//	jmp 0x0041F35F         ; over the lookup by key, to mov [esp+0x10],eax (the offer)
//	nop x 17
const skinRowSite = 0x0041F342

var (
	skinRowOrig = mustHex("8b44241c" + "83c40c" + "3bc3" + "7504" + "33c0" + "eb02" + "8b00" + "8b7c247c" + "50" + "8bcf" + "e8d18f6900")
	skinRowNew  = mustHex("0fb6c0" + "83c40c" + "8b7c247c" + "eb11" + "9090909090909090909090909090909090")
)
