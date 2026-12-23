"""Patch a *working copy* of Dawngate.exe (build 1.0.903.854) so it talks to our server (server/).

Patches (each checks the original bytes first):
  ca       Replace the modulus of the built-in "OTG3 Certificate Authority" (DirtySDK ProtoSSL CA table,
           entry at 0x014647A0, 1024-bit modulus at 0x01301D48, exponent 3) with our own CA's modulus
           (server/certs/ca_modulus.bin from server/tools/make_certs.py), so certificates signed by
           that CA are trusted. Re-run this after regenerating the certificates.
  ca-flag  Clear bit 0 of the OTG3 entry's flags (0x01464960). With the bit set, ProtoSSL's certificate
           verification (0x00CDD690) only accepts OTG3-issued certificates whose common name matches
           "*.ea.com" or "*.easports.com" (else error -100); cleared, our CN=127.0.0.1 certificate passes.
  redirector  Replace the prod Blaze redirector host "gosredirector.ea.com" (0x012E2AD8) with our server's
           address (127.0.0.1 in the local profile). The port (42127) and TLS stay as they are. The client
           checks the redirector certificate's CN (or a subjectAltName) against this string (0x00CE1220,
           error 0x100A), so the certificate must be made for it: make_certs.py <dir> <server host>.
  noupnp   No UPnP on the LAN (roadmap A3). DirtySDK's NetConnStartup (0x00CDBE90) only creates
           ProtoUPnP if its parameters lack "-noupnp"; the JNZ after that strstr (0x00CDBF53) becomes a
           JMP, so the client always runs as if "-noupnp" was given: no SSDP M-SEARCH, no SOAP to the
           router, no AddPortMapping "EA Tunnel".
  upnp-disc  Guard in case anything else drives ProtoUPnP: ProtoUpnpControl's 'disc' command
           (0x00CEB0F1) returns -1 instead of starting discovery, and every other command needs a
           discovered device. Details in docs/RUNNING_THE_CLIENT.md, "Network isolation".
  loopback  Narrowed sockets (roadmap A4; the address is selectable since A5). A 40-byte code cave
           rewrites an IPv4 INADDR_ANY in bind()'s sockaddr to one address (127.0.0.1 in the local
           profile) and jumps to WSOCK32!bind ([0x011AC9CC]); the five `call [bind]` sites and the thunk
           `jmp [bind]` (0x00FD6660) go through it. .text has no padding run long enough (the longest CC
           run is 15 bytes), so the cave sits in the file-alignment slack after .text's last byte
           (0x011AB100) and .text's VirtualSize is raised to its SizeOfRawData to map it. The exe has no
           relocations and no ASLR, so absolute addresses are safe. Same rewrite as the D1 harness's IAT
           hook (gms/engine/experiment.cpp BindHook). Details in docs/RUNNING_THE_CLIENT.md, "Inbound:
           Windows Firewall".
  data-folders  Only with --data-suffix X (roadmap A6, a second test lane): the client's per-user folders
           get the suffix, so a second client copy keeps its own %APPDATA%\\DawngateDataX (Application.log,
           Preferences) and Documents\\DawngateX (portraits.snap). SporeApp_Initialize (0x006B2140) passes
           the defaults L"DawngateData" (0x011FA4F8, 32 bytes before the next string) and L"Dawngate"
           (0x011FA598, 20 bytes) to the registry lookup 0x00A8D0B0 (HKLM ...\\Electronic Arts\\Dawngate
           AppDir / PlayerDir; absent on this PC), which keeps them unless the value exists; their length
           is counted at run time, so a longer name fits as long as the zero padding after it holds it
           (one more character for the Documents name). X is one letter or digit.
  raknet-loopback  Only when the sockets are narrowed to a loopback address other than 127.0.0.1 (A6, lane
           b): RakNet's IPV4_LOOPBACK literal "127.0.0.1" (0x011FDBB8; IPV6_LOOPBACK "::1" follows at
           0x011FDBC4; pointer 0x013F6AC4) becomes that address. RakNet believes it bound the wildcard (the
           cave narrows it underneath), so its bind-time send test (4 zero bytes to its own port, seen in
           a6_run3) went to 127.0.0.1:<its port>, i.e. into the other lane's address. The literal is used
           only by RakNet's SystemAddress code (RakNet_SystemAddress_FixForIPVersion 0x006C3520,
           RakNet_SystemAddress_SetBinaryAddress 0x006C3170 for "localhost", one string compare at
           0x006C3F9A), so for that copy "loopback" means its own address.
  raknet-lan  Only in the lan profile with --client-bind (A5b, found live-critical): RakPeer::Startup
           (0x006D0060) binds the game socket (narrowed by the cave to the LAN address), then sends 4 zero bytes
           to SetToLoopback(4) (0x006C3460: the IPV4_LOOPBACK pointer at 0x013F6AC4) and gives up with result 7
           (SOCKET_FAILED_TEST_SEND) when that send fails. Windows refuses a send from a LAN-bound socket to
           127.0.0.1 (WSAEADDRNOTAVAIL 10049, tried on this PC), so the copy would never start its game network
           and could never reach a GMS. The address doesn't fit the 12-byte literal, so the pointer is repointed
           to a copy of the bound address in the cave's slack (LAN_LOOPBACK_STRING, mapped by the loopback patch);
           the literal itself keeps "127.0.0.1" for its other two users ("localhost", the is-local compare).
  laa      Since Q3b, in every profile (--laa off leaves it out): IMAGE_FILE_LARGE_ADDRESS_AWARE in the PE header
           (characteristics 0x0103 -> 0x0123), so on 64-bit Windows the 32-bit client gets 4 GB of address space
           instead of 2 GB. In a match the client uses about 1.6 GB of its 2 GB and its largest free block is 92-124 MB
           (43-75 MB back in the lobby after a match); a D3D9 draw that needs more fails with D3DERR_OUTOFVIDEOMEMORY
           (q3_run4; docs/SERVER_MODE.md *The client over a long match (Q3b)*). Checked: q3b_run3 played a whole
           30-minute match with the bit and the low 2 GB reserved from outside (va_map.py --reserve-low), so the
           match's allocations lay above 2 GB, without a new assert; H1-live did the same for the engine core alone
           (the host's laa_reserve=2).
  preload  Since SNDBANK, in every profile (--preload off leaves it out): GameClient_PreloadPlayerCharacters (0x0066BD10,
           called at pre-game 03 and at 0x0066CCB9) preloads each player's shaper skin, and with it the shaper's sound
           banks, for the player indexes i < GameSimulator_CountPlayers() (0x008F1110: the number of players and
           spectators, not the highest index). Our match host seats team 2 at indexes 5-9, so with fewer than 6
           participants the red shapers were never preloaded and their ability sounds and voice failed on every other
           client ("Unable to play audio event", GameGraphics.cpp 10310/1571; seen on a public server). The call at
           0x0066BD1F (E8 EC 53 28 00) becomes mov eax,15 (B8 0F 00 00 00; the caller's add esp,0x10 still pops the
           four arguments), so every index 0-14 is looked up: GameSimulator_GetPlayerByIndex (0x008F0D90, a hash map
           lookup, the spectator map for 10-14) returns 0 for an empty index and LabsPlayer_GetNounDef (0x00912160,
           +0x04) 0 for a spectator, and the loop skips both, as the shipped loop already did for spectators at 10+.
  maptable  Since MAPTABLE, in every profile (--maptable off leaves it out): GameEntryManager's map-name method
           (0x00684380; the custom lobby's map line and the game browser's Map column) names a game's map only from a
           one-entry table (0x013F3A78: {L"^labs_global!0x30000001", SM_Map_v5's LevelId 0x946D41FE}, kNumPlayableMaps
           1) and returns null for any other LevelId (the lobby then asserts resultName). Its not-found exit (0x006843D2)
           becomes a jmp to a 45-byte cave in .text's slack (MAP_CAVE, after the bind cave and the LAN string), which
           writes the LevelId as 8 hex digits into the key L"^FE_CustomGameLobby!0x????????" (MAP_KEY, in .tls's slack
           after the TLS template; .tls's VirtualSize raised to its SizeOfRawData so it is mapped, as .text's) and goes
           on as the found path does with that key (0x006843EF: the key check, the locale lookup through the resource
           key parser 0x007D9500, SPStringManager's line lookup 0x00A94540). So every map is named by the line of its
           LevelId in the lobby's own table, which the setup writes into AA_Server.package (patch_locale.py) for every
           installed map; a LevelId without a line gives an empty name (SPStringManager's empty string), no assert.
           SM_Map_v5 keeps its own entry.
  heaplocks  Since UICHAN, in every profile (--heap-locks off leaves it out): Scaleform's memory heaps take their lock only
           when created without Heap_ThreadUnsafe, and the movies' heaps are created with it (UseLocks, heap +0x64: the
           constructors at 0x00D294DF and 0x00D727B3 compute it as !(flags & 1)). flash.net.Socket's thread allocates
           from the movie's heap (0x00EB1DE0 -> AllocAutoHeap 0x00CF8520), so with a connection open the main thread and
           the socket's race on the heap: crashes at random places within a second (docs/development/ui-channel.md).
           Both constructors' not dl; and dl,1 (F6 D2 80 E2 01) become mov dl,1 (B2 01 90 90 90): every heap
           locks. An uncontended lock per allocation of the UI.
  numfmt   Since NUMFMT, in every profile (--number-format off leaves it out): Scaleform's AS3 number-to-string
           (0x00EA69F0, called from the AS3 value conversions) prints a double that isn't a whole number with
           "%.16g" (0x01329B88, which only it reads), and 16 digits show the double nearest 8.2 as 8.199999999999999: the
           profile's averages overran their panel. Its clean-up only
           cuts a "000...1" tail, so 8.3 was fine and 8.2 wasn't. The format becomes "%.15g", which prints every
           one-decimal value as it was meant. From 1e16 up the function raises the digits so that whole numbers print
           exactly; that step (fld [1e16] at 0x00EA6B3C) now reads a 1e15 already in .rdata (0x0135D140), so 16-digit whole
           numbers stay exact instead of turning into 1.23456789012346e+15.
  averages Since AVGPREC, in every profile (--averages off leaves it out): StatsManager_OnShaperHistoryStatsResult
           (0x00AA5E90) made the profile's averages as total * (1 / games) on an x87 at 24 bits, so an average that is an
           exact tenth could land just under it, and the UI's formatNumber cuts: 87 over 10 games showed 8.6, 41 over 5
           showed 8.1. The 97 bytes at 0x00AA63C8 are rewritten in place (.text's slack is nearly used up): with the games
           in st(0), the x87 goes to 53 bits, each of the five doubles in a row is divided by the games, and the control
           word goes back. Real divisions because the reciprocal stays wrong at any precision (7 over 35). The exe has no
           SSE2 doubles, so this stays on the x87. The seconds' integer division and the list's head as shipped.
  profilereload Since PROFILE2, in every profile (--profile-reload off leaves it out): the Profile screen loads a
           player's numbers only when the player it is asked to show differs from the one it shows
           (ProfileUI_SetShownPlayer 0x004EE200: the jnz at 0x004EE25B skips the load for the same id), so its own
           search native for the shown name reloads nothing. The jnz becomes a jmp (75 08 -> EB 08): the same player
           loads again, which the Profile's mode tabs (client_ui/profile/ProfileModes.as) use after the server changed
           the mode its numbers are answered in; a second click on Profile reloads it too.
  allshapers Since PROFILE4, in every profile (--all-shapers off leaves it out): the Profile's Career lists every shaper
           with games, not the five most played. The server sends them all; StatsManager_OnShaperStatsResult (0x00AA5B80)
           keeps a list sorted by games and cuts it at five: an entry that would come last isn't added to a full list
           (cmp ecx, 5; jae at 0x00AA5D8E), and one put in before pushes the last out (cmp ecx, 5; jbe at 0x00AA5DDD).
           Both compare with 127 instead (the most a signed byte holds; the game has fewer shapers). The list's copy
           (0x00AA3BD0) and the profile builder (0x004EF6A0) take any length. EA's own chart draws five rows, so the
           patch goes only with our list that replaces it (client_ui/profile/ShaperList.as, in the archive
           zz_CollectionItems.snap); the match host's copy leaves it out.
  rating   Since RATINGSHOW1, in every profile (--rating off leaves it out): the main menu's profile box has EA's field
           mcProfile.m_glickoText (MainMenuUI.gfx; shown when SetExtendedData's second argument isn't null), and both
           C++ callers (MainMenuUI_OnUserExtendedDataChanged 0x004DE0D0, MainMenuUI_BindExtFunctions 0x004DFFC0) pass
           an empty wide string (0x0199D2A0) as that text. Each now calls a cave in .text's slack after the map-name
           cave (RATING_CAVE) for the text instead: the local user's extended-data value DMAP[0x00070037] (Blaze user
           of the local Blaze id, BlazeUser_GetExtendedDataValue 0x00C8B560, as BlazePlatform_GetUserExtendedInfo
           0x00AD4F90 reads 0x34-0x36), and when it is above 0 the text L"Rating <value>" (built in .tls's slack after
           the map key), else the empty string as shipped. The server sends 0x00070037 only when players are to see
           their rating (dgserver --show-rating), so the switch stays the server's. Sites: 0x004DE1C9 (16 bytes: the
           value's type 7 and pointer stores) and 0x004E0661 (mov ebp,7, whose ebp/ebx the caller stores as type and
           pointer); the cave keeps every register but ebx (the text) and ebp (7 at the second site).
  fade     Since FADE1, in every profile (--fade off leaves it out): the shipped client draws every enemy creature it has,
           by the fog texture's value at its feet (GameGraphics_UpdateCreatureFrame 0x00570140): a pale ghost under 0.5,
           solid above, at once. So a shaper the server handed over early (the host's head start, FOGEDGE, removed by
           FOGEDGE-RM) showed early. Now an enemy creature (noun creature 0x06C27D00 with fowControlsObjectVisibility, another
           team than GameClient_GetLocalTeamMask's, not for an observer, and since COLL3D only while there is a local
           player: the front end's shaper models are such creatures too, and with no player the target was 0) is
           drawn while mVisibleToTeam & the local mask
           (+0x888) is set or (FADE1b) its own fog query (+0x860 -> +0x5C, the fog texture at its feet, 0-255, without
           UpdateCreatureFrame's nearness boost) is at least 160, clearly lit (FADE1c: the texture fades out over about a
           second where the viewer was, so at 50, the radius's rim, an enemy stayed drawn out to 45 units behind a viewer
           walking away; 160 is about 32 units and drops before the bit); hidden otherwise, and its own opacity
           (+0x868) follows that target by the frame's seconds over 0.25 s. The target's test, FadeTarget, sits in
           UpdateCreatureOpacity's first assert block (0x0056E44D, 62 bytes, which only logged; its one store kept).
           FadeStep runs from GameGraphics_UpdateVisibleObject's fogged test (0x00576256, 18 bytes: call, test,
           jnz to its not-drawn exit), so at opacity 0 the creature is skipped as a fogged one is: no model, health bar or
           name. It stamps the frame (+0x86C; not stepped the frame before means off screen or new: straight to the
           target) and marks the object (+0x870 = "FADE"). Room, in place (.text's slack is used up):
           GameGraphics_ApplyCreatureOpacity (0x0056E750, only called by the fog exit's reader with 0) becomes the
           exit's reset (opacity 0, stamped now, so an exit fades in) followed by FadeStep, and
           GameGraphics_UpdateCreatureOpacity's front (0x0056E4DB, 141 bytes) draws a marked creature at opacity 1 with
           the normal materials, else with labsHeroStealth at opacity squared (0 is invisible, 1 nearly solid; grass
           and stealth at most the shipped 0.375), and any other creature as shipped; the glass parameter's load
           (0x0056E706) takes the stored value. +0x864..+0x870 are written only by GameObjectManager_CreateObject and
           these. Sounds are not muted in the window (only the fog step's Set_FOW_Invisible does).
  dgx      Since EXESECT, in every profile (--dgx off leaves it out): room for code and data that no longer fit .text's
           slack (15 bytes left after the caves above). A sixth section .dgx (code, execute, read; not writable) is
           appended: its header in the free slot after .rsrc's (file offset 0x2E0; the headers end at 0x400), VA
           0x01C84000 (the untouched SizeOfImage), 0x1000 bytes virtual and raw, its raw data after the file's end
           aligned to 0x200 (0x0110A800; EA's certificate before it stays as dead bytes), SizeOfImage 0x01884000 ->
           0x01885000, SizeOfCode raised by 0x1000, the security directory zeroed (the certificate has been invalid since
           the first patch and no longer ends the file), the PE checksum left stale as by every other patch. Its first
           8 bytes are DGX_MAGIC; every later piece has a fixed place in DGX_LAYOUT (append-only, so placed pieces never
           move) and is written with dgx_place(). Writable state does not go here: .tls's slack (0x01C000C0-0x01C00200).
  draggrab Since DRAGGRAB1, with .dgx (--drag-grab off leaves it out; --dgx off too): a grab-style middle-mouse drag
           scroll, switched in the game by the preference OptionDragGrab (FNV-1 0x14958012; missing = off). The 12
           bytes at 0x00697EB8 (the joystick's active check) jump to .dgx's draggrab piece (0x01C84010), which reads the
           preference at each drag's first frame (AppPrefs_GetBool) into .tls's slack: off runs the two replaced
           instructions and the shipped joystick; on stores G0 = the cursor's ground point, then each frame casts the
           cursor ray onto the plane z = G0.z and moves the camera's current and target look-at points
           (0x013F5724/0x013F5730) by G0 - G, so the grabbed point stays under the cursor. The two observer release
           sites (0x00697D3C, 0x006981A0) call a helper that skips the cursor's jump back after a grab. State at
           0x01C000C0-0x01C000EF (.tls). The assembly is drag_grab_code()'s docstring.
           Since DRAGGRAB2b the same switch also gives the Options menu's GAME tab the key: the 12 gameplay booleans'
           table (0x011D1988, {FNV-1 of the lower-case name, char *name}) is copied from the exe into .dgx's options
           piece with a 13th entry {0x14958012, "OptionDragGrab"}, since FPSCAP the 14th to 16th {FNV-1,
           "OptionFpsCapBit0..2"} and since HUDSCALE2 the 17th to 19th {FNV-1, "OptionHudScaleBit0..2"}, and
           OptionsUI_GetGameSettings / OptionsUI_SaveSettings read that copy. Since HUDSCALE2 the copy is .dgx's
           options2 piece (0x01C849D0, the names after the table) and each loop's index runs from -8n up to 0 (its
           init `mov reg,-8n`, the readers' displacements at the table's end, the bound `cmp reg,0; jl`), so the table
           can grow past 16 entries (an imm8 bound can't); before, the options piece (0x01C84400) with the bounds
           `cmp reg,0x68; jb` (v0.25.2, 13 entries) or `cmp reg,0x7F; jbe` (FPSCAP, 16). --show's optiontable names
           the table an exe reads (on, old, as-shipped). The option itself (its two settings, the bool app property the cave reads, its default and the
           name Preferences.prop is written with) is config data: patch_config.py's drag-grab lines. Ship the exe with the
           Options movie (zz_Options.snap): an exe with the entry and without the movie's box makes the movie call an
           "is undefined" ExternalInterface name at every opening.
  fpscap   Since FPSCAP, with .dgx (--fps-cap off leaves it out; --dgx off too): the foreground's frame rate limit
           follows the Options menu's choice (60, 100, 120, 144, 165, 240; stored as the three booleans
           OptionFpsCapBit0..2, all off = 100). The frame's call at 0x006B1C1F (right after the frame clock) calls
           .dgx's fpscap piece (0x01C84580), which every 32nd frame reads the three app properties (AppPrefs_GetBool)
           and writes the choice into app +0x24, the foreground's cap the frame limiter takes. Since FPSCAP2 the frame's
           call of the limiter (0x006B1BD2) calls .dgx's framepace piece instead, which holds the foreground's frames
           at a fixed length (a deadline on QueryPerformanceCounter from the last frame's end: a sleep for the bulk, a
           spin for the rest) and leaves the background to the shipped limiter. The match host's copy leaves both out.
           The assembly is fps_cap_code()'s and frame_pace_code()'s docstrings. (CLOCKFIX's frame clock fix, which
           carried each frame's fraction of a millisecond, was removed at the user's word in FPSCAP2: the game is
           handed the frame's whole milliseconds as shipped.)
  pausekey, pausemenu, afkhold  Since PAUSE2, with .dgx (--pause-key/--pause-menu/--afk-hold off leave each out;
           --dgx off all three): the client's side of the pause. pausekey: the AFK listener's key-down
           slot (vtable entry 0x011F03E0) calls .dgx's pausekey piece (0x01C84790), which sends
           GameClient_SendPauseToggle (CD 00 <flags>, the host's toggle request) for VK_PAUSE in a match, not for a
           spectator, then goes on to the listener. pausemenu: OptionsMenu_OnButtonClicked takes action 6 (0x004EC8E5
           04 -> 05; the jump table's sixth entry at 0x004EC9AC, int3 padding as shipped) to .dgx's pausemenu piece
           (0x01C847F0): the same request, then the menu closes. afkhold: GameClient_UpdateClient's AFK check
           (0x0066C72A) jumps to .dgx's afkhold piece (0x01C84850), which restarts the AFK stopwatch while the client
           simulator's pause state (+0x1F) is set. The match host's copy leaves all three out. The assembly is each
           piece's docstring (pause_key_code, pause_menu_code, afk_hold_code, pause_request_code).
  pauseline Since PAUSE2c, with .dgx (--pause-line off leaves it out; --dgx off too): the HUD's paused line.
           ClientFeedback_Update's paused test (0x00669D04, 7 bytes) jumps to .dgx's pauseline piece (0x01C84890),
           which every frame of a match compares the client simulator's pause code (+0x1F) and the HUD alert movie's
           object with the last ones passed on (.tls slack 0x01C001E0) and, on a change, asks the movie's root for its
           child dgPauseLine (getChildByName) and calls its Show(code) (our class client_ui/pauseline/PauseLine.as in
           zz_PauseLine.snap; a movie without it answers null and nothing happens). The match host's copy leaves it
           out. The assembly is pause_line_code()'s docstring.
  quietbalance Since NP5, in every profile (--quiet-balance off leaves it out): the client no longer says "Waypoints
           balance has increased" by itself; the server names every source of Waypoints in notifications of its own.
           LobbyState_HandleMessage (0x00546A40) shows it for the message 0x3D0A90A2 when the old balance isn't 0 and is
           below the new one: cmp eax, ecx; jbe 0x00547364 (the function's end). The jbe at 0x00547269 becomes nop; jmp
           to the same place (0F 86 -> 90 E9, its displacement as it was). The message itself, the top bar's and the
           store's balance stay: they are drawn from the message before it (0x989321AA) and the stored values.
  ownership Since ECONC1 (--ownership off leaves it out): shaper skins and wards are owned by the inventory again, as in
           build 754 (854's hotfix made everything but perks and gems owned). The 11 inlined guards after
           Collection_GetCollectionItemFromAsset become a type-mask test (mov edx, 0x2E; bt edx, eax; jc/jnc), so skins,
           perks, gems and wards ask the inventory and shapers, announcers, avatars and the loadout page stay owned; shaper
           select's skin page (0x0051E35B) and ward carousel (0x0051B680) call Collection_IsOwned(asset) in place of
           854's dead "client data exists" test. All in place (ownership_sites()); the Shaper Gallery's details
           (0x0050E7AF) stay as shipped.
  skinrow  Since COLLBASE (--skin-row off leaves it out): the Collection's details list a shaper's default skin first in
           its row of skins. CollectionUI_GetShaperOverviewData (0x0041E5C0) drops every skin without a store offer, and
           takes the default's from Collection_IsOwned's second result, which 854 fills for perks and gems only, so the
           default never had one. The 29 bytes at 0x0041F342 (right after that call): movzx eax,al (owned, as a shaper
           always is, stands for the offer: an owned entry's offer is only tested against null); add esp,0xc;
           mov edi,[esp+0x7c]; jmp to the offer's store; nops. The match host's copy leaves it out.
  monitor  Since MONITORSEL, with .dgx (--monitor off leaves it out; --dgx off too): the match's window goes to the monitor
           the game's window is on, not to the primary one. As shipped a Borderless Window is placed at (0, 0) with the
           size of D3D adapter 0's monitor, the windowed front end is centred in the primary's work area, and exclusive
           Fullscreen runs on the device's adapter (0, the primary). Five sites call .dgx's monitor piece (0x01C84C50):
           the render manager's monitor size (0x00996300, slot +0x2C) answers the size of the window's monitor
           (MonitorFromWindow, MONITOR_DEFAULTTOPRIMARY) and keeps its rectangle (.tls slack 0x01C000F0); the borderless
           SetWindowPos (0x007658C8, HWND_TOP only) takes that rectangle's top left; the windowed centring
           (0x007656CF, SPI_GETWORKAREA) takes the window's monitor's work area when the window fits in it; and the
           display-mode chooser's Fullscreen getter (0x0096B0D5) answers no while the window is on another monitor than
           the device's adapter's, whose Borderless getter (0x0096B0ED) then answers yes, so Fullscreen there is a
           borderless window on that monitor. Every failure falls back to the shipped call. The match host's copy
           leaves it out. The assembly is monitor_code()'s docstring.
  frontfit Since FRONTFIT, with .dgx (--front-fit off leaves it out; --dgx off too): the front end's window fits the
           primary monitor's work area. As shipped the display-mode chooser (0x0096B080) sizes the front end from
           WindowSizeWidth/Height or, when they are not stored, from 3/4 of the monitor's width (16:9), and never looks
           at the height: on a wide monitor (2560 x 1080, 3440 x 1440) the window runs off the bottom of the screen.
           The chooser's common exit (0x0096B32F, both the stored and the computed size, front end only) calls .dgx's
           frontfit piece (0x01C84E50): when the size with the framed front end's frame (AdjustWindowRectEx, the
           style the game gives it at the start) and centred, as the canvas centres it, would leave the work area
           (SystemParametersInfoA(SPI_GETWORKAREA)), the size becomes the largest exact 16:9 (16k x 9k) that fits. A
           size that fits stays exactly as it is; Preferences.prop is never written. Any failed call keeps the size.
           The match host's copy leaves it out. The assembly is front_fit_code()'s docstring.
  rankgate Since MOD5a, with .dgx (--rank-gate off leaves it out; --dgx off too): ability ranks open at the levels a
           map's LevelUpTuning asks for. LabsPlayer_GetMaxAbilityRank (0x009136A0), the only reader of the tuning's
           abilityRankFrequency and ultimateRankFrequency, divides by the whole word; every classic tuning holds 2 and 5
           there (high halves 0). Its Q/W/E division (0x0091378F) jumps to .dgx's rankgate_qwe piece (0x01C84FC0):
           cap min(maxAbilityRank, (level + 1 + hi) / lo) of the word's halves; its R division (0x00913723) to the
           rankgate_r piece (0x01C84F80): with the high half kR 0 the shipped instructions and path, else
           min(maxUltimateRank + s, (level - 1 + kR) / lo + s) without the level count - 2 case. Classic's caps stay
           exactly as shipped; a mod's 0x00020002 / 0x00010005 open Q/W/E rank r at level 2r - 3 and R's ranks 1-4 at
           5, 10, 15, 20. The bytes are the ones a live test proved (MOD0). The match host's copy carries it too. The assembly is rank_gate_q_code()'s and rank_gate_r_code()'s docstrings.
  rankpips Since MOD7, with .dgx (--rank-pips off leaves it out; --dgx off too): the ability bar's rank pips show the
           rank minus the tuning's ranks beyond the bar's pips. FUN_00407EB0 hands the slot's rank to the pip helper
           FUN_00402E60 (visible = i < rank on five clips; R's symbol draws three); at 0x004080AD it jumps to .dgx's
           rankpips piece (0x01C84F50) and its tail (0x01C84FE0): offset = maxAbilityRank - 5 for Q/W/E,
           maxUltimateRank - 3 for R, never below 0, and 0 when the active tuning's handle or data is null; the rank
           pushed is rank - offset, never below 0. Classic's tuning (5, 3) gives offset 0: its pips as shipped. A
           mod's (6, 4): rank 6 shows five pips, R rank 4 three. The match host's copy carries it too (inert). The
           assembly is rank_pips_code()'s and rank_pips_tail_code()'s docstrings.
  shopsets Since ITEMSETS4, with .dgx (--shop-sets off leaves it out; --dgx off too): the class in the match shop's
           movie (client_ui/itemshop/ShopSets.as) can add builds to the shop's list "Recommended Items" and read the played shaper's Noun name. Two entries of the
           shop's callback table that point to a bare ret, OnResultClicked (0x013E1198) and OnSearchSubmit
           (0x013E1190), point to .dgx's shopsets (0x01C85040) and shopname (0x01C852C0) pieces; shopnoun (0x01C85000)
           is their helper. With it .dgx has 0x2000 bytes (SizeOfImage 0x01886000; without it 0x1000): the second page
           holds the three. Without the class nothing calls them. The match host's copy is patched without it. What they
           do: shop_sets_code()'s and shop_name_code()'s docstrings.

Profiles (roadmap A5, docs/RUNNING_THE_CLIENT.md "Playing across machines (A5)"):
  local    (default) everything above; redirector host 127.0.0.1 (or a loopback address given as [host]
           or --server-host) and every wildcard bind narrowed to that loopback address (127.0.0.1 by
           default; --client-bind may name another loopback address). With --laa off the output is
           identical to the A4 version of this script for 127.0.0.1 (Q3b's default adds the LAA bit). Lane b (A6, docs/RUNNING_THE_CLIENT.md *Test lanes (A6,
           A6b)*) is this profile with 127.0.0.2 and --data-suffix B, lanes c and d (A6b) with 127.0.0.3 / C
           and 127.0.0.4 / D (re/scripts/setup_lane.py).
  lan      for a server on another machine (or on this one's LAN address): the redirector host is
           --server-host (an IPv4 address that isn't loopback or wildcard; public ones too). The loopback patch
           is left out, so the client's sockets bind 0.0.0.0 as shipped, unless --client-bind <IPv4>
           narrows them to that address of this machine instead (then also raknet-lan). ca, ca-flag, noupnp
           and upnp-disc stay.

The first run saves the untouched exe as Dawngate.exe.orig next to it; every run patches from that
backup, so re-running is safe and switching profiles is just another run. Refuses to touch the pristine
extractions under client/ia_*. patch_bytes() does the work on a byte buffer (tests:
re/scripts/test_patch_client.py).

--show prints what an exe carries (redirector host, bind cave address, data folders, the CA modulus's
SHA-256 prefix) as key=value lines and changes nothing; run_session.ps1 -Lane uses it to check a lane's copy.

Usage:
    .venv/Scripts/python -I re/scripts/patch_client.py <working copy Dawngate.exe> <ca_modulus.bin> [host]
        [--profile local|lan] [--server-host <IPv4>] [--client-bind <IPv4>] [--data-suffix <X>]
    .venv/Scripts/python -I re/scripts/patch_client.py --show <Dawngate.exe>
e.g. .venv/Scripts/python -I re/scripts/patch_client.py client/run_854/Dawngate/game/Dawngate.exe server/certs/ca_modulus.bin
     .venv/Scripts/python -I re/scripts/patch_client.py client/run_854_b/Dawngate/game/Dawngate.exe
        server/certs/lane_b/ca_modulus.bin 127.0.0.2 --data-suffix B
     .venv/Scripts/python -I re/scripts/patch_client.py <copy>/Dawngate/game/Dawngate.exe server/certs/lan/ca_modulus.bin
        --profile lan --server-host 192.168.1.20
"""
import argparse
import hashlib
import ipaddress
import os
import shutil
import struct
import sys

import pefile

IMAGE_BASE = 0x00400000
OTG3_ENTRY = 0x014647A0          # ProtoSSLCACertT: Country[32] State[32] City[32] Org[32] Unit[256] Common[64] ...
OTG3_FLAGS = 0x01464960          # u32 flags; bit 0 = only *.ea.com / *.easports.com subjects
OTG3_KEYINFO = 0x01464964        # u32 modulus size, u32 modulus pointer, u32 exponent size, exponent bytes
OTG3_MODULUS = 0x01301D48
OTG3_MODULUS_HEAD = bytes.fromhex("9275a15b080240b8")
REDIRECTOR_HOST = 0x012E2AD8
REDIRECTOR_ORIG = b"gosredirector.ea.com\0"
# NetConnStartup: push "-noupnp"; push params; mov [netconn],esi; call strstr; add esp,8; test eax,eax
NOUPNP_STRSTR = 0x00CDBF3D
NOUPNP_STRSTR_ORIG = bytes.fromhex("6848173001" "57" "8935e022bf01" "e8f00b3000" "83c408" "85c0")
# ... jnz +0x20 (skip ProtoUpnpCreate); call ProtoUpnpCreate; mov [esi+0x10],eax
NOUPNP_JNZ = 0x00CDBF53
NOUPNP_JNZ_ORIG = bytes.fromhex("7520" "e8e6f70000" "894610")
NOUPNP_JMP = b"\xeb"                      # jmp +0x20: always take the "-noupnp" path
# ProtoUpnpControl 'disc': call (reset discovery state); mov dword [esi+0xaa8],1; xor eax,eax; pop esi
UPNP_DISC = 0x00CEB0F1
UPNP_DISC_ORIG = bytes.fromhex("e86af3ffff" "c786a80a000001000000" "33c0" "5e")
UPNP_DISC_NEW = bytes.fromhex("83c8ff" "eb0c")  # or eax,-1; jmp 0x00CEB102 (pop esi; ...; ret)
# Narrowed sockets: every reference to the bind IAT slot in the exe (none outside .text)
BIND_IAT = 0x011AC9CC                     # WSOCK32!bind, imported by ordinal 2
BIND_CALLS = (
    0x006D9344,   # RakNet SocketLayer: probe whether a port is free (bind, then closesocket)
    0x006D94B7,   # RakNet SocketLayer: CreateBoundSocket (the game network socket after login)
    0x006D9551,   # ... same, retry after WSAEADDRINUSE
    0x0084923B,   # utfsockets Socket_imp_Win32.cpp: Socket::Bind
    0x0107E04A,   # a socket wrapper's bind(this+4) (no Ghidra function yet)
)
BIND_THUNK = 0x00FD6660                   # jmp [bind], called by DirtySDK's SocketBind (0x00CE7EF0)
CALL_BIND = bytes.fromhex("ff15") + BIND_IAT.to_bytes(4, "little")
JMP_BIND = bytes.fromhex("ff25") + BIND_IAT.to_bytes(4, "little")
TEXT_VSIZE = 0x00DAA0FB                   # .text VirtualSize; SizeOfRawData is 0x00DAA200
LOOPBACK_CAVE = 0x011AB100                # in .text's file-alignment slack (zeros up to 0x011AB200)


def bind_cave_code(address="127.0.0.1"):
    """The cave: narrow an IPv4 INADDR_ANY in bind()'s sockaddr to `address`, then jmp [bind]."""
    return bytes.fromhex(
        "8b442408"          # mov eax,[esp+8]          ; name
        "85c0"              # test eax,eax
        "741a"              # jz go
        "837c240c08"        # cmp dword [esp+0xc],8    ; namelen
        "7c13"              # jl go
        "66833802"          # cmp word [eax],2         ; AF_INET
        "750d"              # jne go
        "83780400"          # cmp dword [eax+4],0      ; INADDR_ANY
        "7507"              # jne go
        "c74004"            # mov dword [eax+4],<address>  (network order: 127.0.0.1 = 0x0100007F)
    ) + ipaddress.IPv4Address(address).packed + JMP_BIND  # go: jmp [bind]  (eax and flags are free)


LOOPBACK_CAVE_CODE = bind_cave_code()
PROFILES = ("local", "lan")
# A6: the per-user folder names (UTF-16LE, NUL-terminated) and the bytes each may use up to the next string
APPDIR_DEFAULT = 0x011FA4F8               # L"DawngateData": %APPDATA%\DawngateData
APPDIR_ROOM = 0x20                        # next: L"HKEY_LOCAL_MACHINE\...\PlayerDir" at 0x011FA518
PLAYERDIR_DEFAULT = 0x011FA598            # L"Dawngate": Documents\Dawngate
PLAYERDIR_ROOM = 0x14                     # next: L"noAsserts" at 0x011FA5AC
DATA_FOLDERS = ((APPDIR_DEFAULT, APPDIR_ROOM, "DawngateData"), (PLAYERDIR_DEFAULT, PLAYERDIR_ROOM, "Dawngate"))
# A6: RakNet's IPV4_LOOPBACK (and the padding before IPV6_LOOPBACK "::1" at 0x011FDBC4)
RAKNET_LOOPBACK = 0x011FDBB8
RAKNET_LOOPBACK_ORIG = b"127.0.0.1\0\0\0::1\0"
RAKNET_LOOPBACK_ROOM = 12
# A5b: RakNet's `const char *IPV4_LOOPBACK` (read by SetToLoopback 0x006C3460 and FixForIPVersion 0x006C3520) and where
# the lan profile's narrowed address goes instead (16 bytes in the cave's slack, after the 40-byte cave)
RAKNET_LOOPBACK_PTR = 0x013F6AC4
LAN_LOOPBACK_STRING = 0x011AB130
LAN_LOOPBACK_ROOM = 16
# Q3b: IMAGE_FILE_HEADER.Characteristics (build 854: relocations stripped, executable, 32-bit machine) and the LAA bit
CHAR_BUILD = 0x0103
CHAR_LAA = 0x0020
# SNDBANK: GameClient_PreloadPlayerCharacters (0x0066BD10): push edi (sim); call GameSimulator_CountPlayers (0x008F1110),
# its loop bound; becomes mov eax,15 (the caller's add esp,0x10 still pops the four pushed arguments)
PRELOAD_COUNT = 0x0066BD1F
PRELOAD_COUNT_ORIG = bytes.fromhex("e8ec532800")
PRELOAD_COUNT_NEW = bytes.fromhex("b80f000000")
# MAPTABLE: GameEntryManager's map-name method (0x00684380) searches its one-entry table (0x013F3A78: {display key,
# LevelId}, kNumPlayableMaps 1) for the game's LevelId; the loop and its not-found exit (return null)
MAP_LOOP = 0x006843C1
MAP_LOOP_ORIG = bytes.fromhex("33c9" "3904cd7c3a3f01" "741b" "41" "83f901" "72f1")  # xor ecx,ecx; cmp; jz; inc; cmp 1; jc
MAP_MISS = 0x006843D2                     # not found: pop edi; mov eax,ebx (0); pop ebx; mov ecx,[esp+0x20] ...
MAP_MISS_ORIG = bytes.fromhex("5f" "8bc3" "5b" "8b4c2420")
MAP_FOUND = 0x006843E7                    # found: push esi; mov esi,[ecx*8+0x013F3A78] (the display key)
MAP_FOUND_ORIG = bytes.fromhex("56" "8b34cd783a3f01")
MAP_RESUME = 0x006843EF                   # cmp esi,edi; jz ...: the key's check, its locale lookup, the return
MAP_RESUME_ORIG = bytes.fromhex("3bf7" "740d")
MAP_CAVE = 0x011AB140                     # in .text's slack after the bind cave (0x011AB100) and the LAN string
TLS_VA, TLS_VSIZE, TLS_RAW = 0x01C00000, 0x39, 0x200   # .tls: the TLS template is 0x01C00000-0x01C00038
MAP_KEY = 0x01C00040                      # the key the cave writes, in .tls's slack (writable)
MAP_KEY_PREFIX = "^FE_CustomGameLobby!0x"  # the lobby's own table; the line id is the LevelId
MAP_KEY_TEXT = MAP_KEY_PREFIX + "00000000"
MAP_KEY_ROOM = 0x40


def map_cave_code():
    """The map-name cave, reached from the not-found exit with eax = the game's LevelId: write the id as 8 hex digits
    into the key L"^FE_CustomGameLobby!0x????????" (MAP_KEY) and go on as the found path does with that key."""
    hex_at = MAP_KEY + 2 * len(MAP_KEY_PREFIX)
    code = bytes.fromhex(
        "b908000000"        # mov ecx,8
        "8bd0"              # l: mov edx,eax
        "83e20f"            # and edx,0xf
        "80c230"            # add dl,'0'
        "80fa39"            # cmp dl,'9'
        "7603"              # jbe s
        "80c207"            # add dl,7            ; 'A'..'F'
        "6689144d"          # s: mov [ecx*2+hex-2],dx
    ) + (hex_at - 2).to_bytes(4, "little") + bytes.fromhex(
        "c1e804"            # shr eax,4
        "e2e3"              # loop l
        "56"                # push esi            ; as the found path does
        "be"                # mov esi,MAP_KEY
    ) + MAP_KEY.to_bytes(4, "little") + b"\xe9"
    rel = (MAP_RESUME - (MAP_CAVE + len(code) + 4)) & 0xFFFFFFFF
    return code + rel.to_bytes(4, "little")  # jmp MAP_RESUME


MAP_CAVE_CODE = map_cave_code()
MAP_MISS_NEW = b"\xe9" + ((MAP_CAVE - (MAP_MISS + 5)) & 0xFFFFFFFF).to_bytes(4, "little")  # jmp MAP_CAVE

# RATINGSHOW1: the profile box's rating text. Both SetExtendedData callers build GFx values {0, type, value} of 0x18
# bytes: wins (type 3, int) and the rating (type 7, a wide string: the empty string 0x0199D2A0).
RATING_SITE1 = 0x004DE1C9                 # MainMenuUI_OnUserExtendedDataChanged: mov [esp+0x58],7; mov [esp+0x5c],empty
RATING_SITE1_ORIG = bytes.fromhex("c744245807000000" "c744245ca0d29901")
RATING_SITE2 = 0x004E0661                 # MainMenuUI_BindExtFunctions: mov ebp,7 (stored at 0x004E067A, ebx at 0x004E067E)
RATING_SITE2_ORIG = bytes.fromhex("bd07000000")
RATING_NEXT2 = bytes.fromhex("8954244c" "c744245003000000" "89442454" "89542464" "896c2468" "895c246c")  # unchanged
EMPTY_WSTRING = 0x0199D2A0                # the shared empty wide string both callers pass
PLATFORM_PTR = 0x01BB6154                 # SporeOnline_GetPlatform (0x00AD3800) returns [0x01BB6154]
FIND_USER = 0x00C8AFD0                    # UserManager_FindUserByBlazeId (ecx = user manager; id lo, hi), ret 8
GET_EXT_VALUE = 0x00C8B560                # BlazeUser_GetExtendedDataValue (ecx = user; component, key, &int64), ret 0xC
RATING_KEY = 0x37                         # DMAP[0x00070037] (component 7 << 16 | 0x37): the rating to show
# UICHAN: the two heap constructors' UseLocks (heap +0x64), which the movies' sockets need
HEAP_LOCKS = (0x00D294E1, 0x00D727B5)
HEAP_LOCKS_ORIG = bytes.fromhex("f6d280e201")  # not dl; and dl,1: !(flags & Heap_ThreadUnsafe)
HEAP_LOCKS_NEW = bytes.fromhex("b201909090")   # mov dl,1; nop; nop; nop
# NUMFMT: Scaleform's number-to-string (0x00EA69F0): its format and the value from which it raises the digits
NUMFMT_FORMAT = 0x01329B88
NUMFMT_FORMAT_ORIG = b"%.16g\0"
NUMFMT_FORMAT_NEW = b"%.15g\0"
NUMFMT_STEP = 0x00EA6B3C
NUMFMT_STEP_ORIG = bytes.fromhex("dd05d87b3001")  # fld qword ptr [0x01307BD8]: 1e16
NUMFMT_STEP_NEW = bytes.fromhex("dd0540d13501")   # fld qword ptr [0x0135D140]: 1e15
NUMFMT_1E15 = 0x0135D140                          # a 1e15 double in .rdata
NUMFMT_1E15_VALUE = bytes.fromhex("00003426f56b0c43")
# PROFILE2: ProfileUI_SetShownPlayer (0x004EE200) reloads the Profile only for another player; the jump past the same
# player's id becomes unconditional, so the same player loads again (the Profile's mode tabs, a second Profile click)
PROFILE_RELOAD_SITE = 0x004EE25B
PROFILE_RELOAD_ORIG = bytes.fromhex("7508")  # jnz 0x004EE265: the low dword differs, so set it
PROFILE_RELOAD_NEW = bytes.fromhex("eb08")   # jmp 0x004EE265: always
# PROFILE4: StatsManager_OnShaperStatsResult (0x00AA5B80) keeps the five most played shapers of the ShaperStats group; the
# two compares of its list's length with 5 (each with the jump after it) compare with 127
ALL_SHAPERS_SITES = (
    (0x00AA5D8E, bytes.fromhex("83f905736e"), bytes.fromhex("83f97f736e")),  # cmp ecx,5; jae: a full list takes no last
    (0x00AA5DDD, bytes.fromhex("83f905761f"), bytes.fromhex("83f97f761f")),  # cmp ecx,5; jbe: else the last one goes
)
# NP5: LobbyState_HandleMessage (0x00546A40), the balance message 0x3D0A90A2: "Waypoints balance has increased" is shown
# only when the new balance is above the old one; the jump past it becomes unconditional
QUIET_BALANCE_SITE = 0x00547267
QUIET_BALANCE_ORIG = bytes.fromhex("3bc1" "0f86f5000000")  # cmp eax, ecx; jbe 0x00547364: the function's end
QUIET_BALANCE_NEW = bytes.fromhex("3bc1" "90" "e9f5000000")  # cmp eax, ecx; nop; jmp 0x00547364
# ECONC1: skins and wards owned by the inventory again (build 754's check, which 854's hotfix made "always owned").
# Each of the 11 inlined guards "type 2 or 3 asks the inventory, else owned" (right after
# Collection_GetCollectionItemFromAsset 0x008784F0, eax = the item's collection type) becomes a bit test of the type in
# OWNERSHIP_MASK: mov edx, MASK; bt edx, eax; and the guard's second jump with its displacement kept, jc where both
# jumps went to the inventory path (form "A"), jnc where the first fell into it and the second skipped it ("B"). bt
# takes the bit index mod 32, so the unknown type -1 (bit 31) stays owned. 0x2E = skins (1), perks (2), gems (3),
# wards (5); shapers (0) stay always owned (the user's rule: shapers stay free), as do the loadout page, announcers and
# avatars. edx is dead at every guard (it follows a call; both exits write or ignore it).
OWNERSHIP_MASK = 0x2E
COLLECTION_IS_OWNED = 0x00878840              # cdecl bool (asset, offer **out or 0), callee keeps ebx/esi/edi/ebp
OWNERSHIP_GUARDS = (                          # (va, the shipped 10 bytes, form, what)
    (0x0087886A, "83f802740a83f8037405", "A", "Collection_IsOwned's guard"),
    (0x00878914, "83f802740583f8037530", "B", "Collection_IsOnSale's guard"),
    (0x00878B4A, "83f802740983f8037404", "A", "the Owned tag predicate's guard"),
    (0x00878BB1, "83f802741083f803740b", "A", "the Unowned tag predicate's guard"),
    (0x00879457, "83f802740983f8037404", "A", "the first sort's guard (left item)"),
    (0x008794B7, "83f802740983f8037404", "A", "the first sort's guard (right item)"),
    (0x00879617, "83f802740983f8037404", "A", "the second sort's guard (left item)"),
    (0x0087967A, "83f802740983f8037404", "A", "the second sort's guard (right item)"),
    (0x0087A3D3, "83f802740583f803755c", "B", "Collection_GetDescription's guard"),
    (0x0087B3EE, "83f802740583f8037530", "B", "the search filter's first guard"),
    (0x0087B5AF, "83f802740583f8037538", "B", "the search filter's second guard"),
)
# ShaperSelect_RefreshSkins 0x0051E070: the skin card's owned byte (+0x1FE8[i]) was "client data exists" (854's dead
# lookup: mov ecx,[esp+0x80]; mov [esp+0x48],eax; xor al,al; cmp [ecx+0x24],ebx; je; mov al,1). Now the offer is kept,
# then al = Collection_IsOwned(esi = the skin asset, 0); the 5 bytes left are nops. Only al is read afterwards.
OWNERSHIP_SKINS_SITE = 0x0051E35B
OWNERSHIP_SKINS_ORIG = bytes.fromhex("8b8c2480000000" "89442448" "32c0" "395924" "7402" "b001")
# ShaperSelectUI_FillWardData 0x0051B0A0: a ward's "owned" cl (canBuy = offer && !cl) was "client data exists" (mov
# edx,[esp+0x88]; xor cl,cl; cmp [edx+0x24],ebx; je; mov cl,1). Now eax (the offer) is kept around
# cl = Collection_IsOwned(edi = the ward asset, 0).
OWNERSHIP_WARDS_SITE = 0x0051B680
OWNERSHIP_WARDS_ORIG = bytes.fromhex("8b94248800000032c9395a247402b101")


def _call(at, target):
    """E8 rel32 at `at` to `target`."""
    return b"\xe8" + struct.pack("<i", target - (at + 5))


def ownership_sites():
    """ECONC1's sites: [(va, shipped bytes, new bytes, what)], each the same length. ShaperDetails_Refresh's skins
    (0x0050E7AF, the Shaper Gallery of shaper select) stay as 854 has them on purpose: restored, the gallery could buy a
    skin during shaper select that the match's skin list can't hold (ECON-R2 4)."""
    out = []
    for va, orig, form, what in OWNERSHIP_GUARDS:
        orig = bytes.fromhex(orig)
        jump = b"\x72" if form == "A" else b"\x73"  # jc / jnc, the second jump's displacement kept
        out.append((va, orig, b"\xba" + struct.pack("<I", OWNERSHIP_MASK) + b"\x0f\xa3\xc2" + jump + orig[9:], what))
    va = OWNERSHIP_SKINS_SITE
    skins = (bytes.fromhex("89442448" "6a00" "56")                       # mov [esp+0x48],eax; push 0; push esi
             + _call(va + 7, COLLECTION_IS_OWNED) + bytes.fromhex("83c408") + b"\x90" * 5)  # call; add esp,8; nops
    out.append((va, OWNERSHIP_SKINS_ORIG, skins, "shaper select's skin page (owned byte)"))
    va = OWNERSHIP_WARDS_SITE
    wards = (bytes.fromhex("50" "6a00" "57")                             # push eax; push 0; push edi
             + _call(va + 4, COLLECTION_IS_OWNED) + bytes.fromhex("83c408" "8ac8" "58" "90"))  # add esp,8; mov cl,al; pop eax
    out.append((va, OWNERSHIP_WARDS_ORIG, wards, "shaper select's ward carousel (owned)"))
    return out
# COLLBASE: the default skin in the Collection's row of skins (CollectionUI_GetShaperOverviewData)
SKIN_ROW_SITE = 0x0041F342
SKIN_ROW_ORIG = bytes.fromhex(
    "8b44241c"    # mov eax,[esp+0x1c]: Collection_IsOwned's second result, the offer (null for a shaper)
    "83c40c"      # add esp,0xc
    "3bc3" "7504" "33c0" "eb02" "8b00"  # eax = eax ? its key : 0
    "8b7c247c"    # mov edi,[esp+0x7c]: the store
    "50" "8bcf" "e8d18f6900")           # call EcommerceManager_FindOfferByKey: eax = the offer, null for key 0
SKIN_ROW_NEW = bytes.fromhex("0fb6c0" "83c40c" "8b7c247c" "eb11") + b"\x90" * 17  # movzx eax,al; ...; jmp 0x0041F35F
# AVGPREC: the profile's averages, in StatsManager_OnShaperHistoryStatsResult with the games in st(0)
AVERAGES_BLOCK = 0x00AA63C8
# as shipped: 1 / games, the seconds' integer division and the list's head, then each total times the reciprocal
AVERAGES_ORIG = bytes.fromhex(
    "d9e8" "8b842490000000" "def1" "33d2" "f7f1" "8b5c2414" "83c378" "dd442468" "d8c9" "89842490000000" "8b03" "dd5c2468"
    "8bf0" "dd442470" "89742410" "d8c9" "dd5c2470" "dd442478" "d8c9" "dd5c2478" "dd842480000000" "d8c9" "dd9c2480000000"
    "dc8c2488000000" "dd9c2488000000")
AVERAGES_NEW = bytes.fromhex(
    "50"              # push eax: a slot for the x87's control word
    "d93c24"          # fnstcw word ptr [esp]: the game's
    "687f020000"      # push 0x27f: 53-bit precision, round to nearest, exceptions masked
    "d92c24"          # fldcw word ptr [esp]
    "58"              # pop eax
    "8d54246c"        # lea edx,[esp+0x6c]: the first total ([esp+0x68] before the push)
    "6a05"            # push 5: kills, deaths, assists, CS, vim, five doubles in a row
    "58"              # pop eax
    "dd02"            # loop: fld qword ptr [edx]; st(1) is the games
    "d8f1"            # fdiv st(0),st(1)
    "dd1a"            # fstp qword ptr [edx]
    "83c208"          # add edx,8
    "48"              # dec eax
    "75f4"            # jne loop
    "ddd8"            # fstp st(0): the games
    "d92c24"          # fldcw word ptr [esp]: the game's again
    "58"              # pop eax
    "8b842490000000"  # from here as shipped: mov eax,[esp+0x90], the seconds
    "33d2"            # xor edx,edx
    "f7f1"            # div ecx
    "89842490000000"  # mov [esp+0x90],eax
    "8b5c2414"        # mov ebx,[esp+0x14]
    "83c378"          # add ebx,0x78
    "8b03"            # mov eax,[ebx]
    "8bf0"            # mov esi,eax
    "89742410"        # mov [esp+0x10],esi
) + b"\x90" * 26
# FADE1: the fade at the fog's edge. An enemy creature is drawn while its team sees it (mVisibleToTeam & the local mask)
# or (FADE1b) the client's own fog texture at its feet is lit, fading in and out over 0.25 s. Observers as shipped.
FADE_APPLY = 0x0056E750       # GameGraphics_ApplyCreatureOpacity: called only by the fog exit (95's reader, 0x006BBAF0)
FADE_APPLY_ORIG = bytes.fromhex(  # its 215 bytes and the 9 bytes of int3 padding before 0x0056E830
    "53568b74240c33c039869008000068391d00000f95c06860f41d0150e84f83320083c40c85c0741c6a005068391d0000"
    "6860f41d016884061e016a00e84f7e320083c4188b9e9008000085db0f8482000000578b7b7c2b7b78c1ff024f787490"
    "8b4b788b14b98d04b96a0052e85f2bffff8bf033c085f60f95c068441d00006860f41d0150e8e682320083c41485c074"
    "1c6a005068441d00006860f41d01687c061e016a00e8e67d320083c41885f67406837e040174074f79a65f5e5bc3d944"
    "2414518b4e08d91c245651e8e0fbffff83c40c5f5e5bc3cccccccccccccccccc"
)
# the fog exit: the fade starts hidden and stamped now, so the next frame fades in; then FadeStep (0x0056E76A), called
# by GameGraphics_UpdateVisibleObject for each object on screen: al = 1 when the object is not drawn
FADE_APPLY_NEW = bytes.fromhex(
    "8b442404"                  # 0056e750 mov eax, dword ptr [esp + 4]: the object
    "83a06808000000"            # 0056e754 and dword ptr [eax + 0x868], 0: the fade's opacity: 0
    "8b0d38a05901"              # 0056e75b mov ecx, dword ptr [0x159a038]: GameGraphics
    "8b09"                      # 0056e761 mov ecx, dword ptr [ecx]: its frame number
    "89886c080000"              # 0056e763 mov dword ptr [eax + 0x86c], ecx: the stamp: stepped this frame
    "c3"                        # 0056e769 ret
    "f6c101"                    # 0056e76a test cl, 1: FadeStep (edi object, eax noun, cl flags, ebx the visitor): fogged?
    "7411"                      # 0056e76d je 0x56e780
    "80b8cd02000000"            # 0056e76f cmp byte ptr [eax + 0x2cd], 0: fowControlsObjectVisibility
    "7408"                      # 0056e776 je 0x56e780
    "b001"                      # 0056e778 mov al, 1: fogged, as shipped: not drawn
    "c3"                        # 0056e77a ret
    "5e"                        # 0056e77b pop esi
    "59"                        # 0056e77c pop ecx
    "31c0"                      # 0056e77d xor eax, eax
    "c3"                        # 0056e77f ret
    "85c0"                      # 0056e780 test eax, eax: no noun
    "74f9"                      # 0056e782 je 0x56e77d
    "80b8cd02000000"            # 0056e784 cmp byte ptr [eax + 0x2cd], 0: fowControlsObjectVisibility
    "74f0"                      # 0056e78b je 0x56e77d
    "8138007dc206"              # 0056e78d cmp dword ptr [eax], 0x6c27d00: not a creature
    "75e8"                      # 0056e793 jne 0x56e77d
    "51"                        # 0056e795 push ecx: the flags, which the caller reads again
    "56"                        # 0056e796 push esi
    "e8d4fcffff"                # 0056e797 call 0x56e470: LocalViewAsShipped: no local player, or an observer
    "84c0"                      # 0056e79c test al, al: as shipped from here: grass or stealth 0.5
    "75db"                      # 0056e79e jne 0x56e77b
    "6a00"                      # 0056e7a0 push 0
    "e879e60f00"                # 0056e7a2 call 0x66ce20: GameClient_GetLocalTeamMask(0)
    "59"                        # 0056e7a7 pop ecx
    "0fb6574d"                  # 0056e7a8 movzx edx, byte ptr [edi + 0x4d]
    "0fa3d0"                    # 0056e7ac bt eax, edx: the object's team (+0x4D) in the mask: drawn as shipped
    "72ca"                      # 0056e7af jb 0x56e77b
    "e89dfcffff"                # 0056e7b1 call 0x56e453: FadeTarget (0x0056E453): esi = the target
    "e8d5083800"                # 0056e7b6 call 0x8ef090: GameSimulator_GetCurrent
    "50"                        # 0056e7bb push eax
    "e8ffb13800"                # 0056e7bc call 0x8f99c0: GameTimeManager_GetDeltaSeconds: the frame's seconds
    "d91c24"                    # 0056e7c1 fstp dword ptr [esp]
    "f30f100424"                # 0056e7c4 movss xmm0, dword ptr [esp]
    "59"                        # 0056e7c9 pop ecx
    "f30f59056cf81b01"          # 0056e7ca mulss xmm0, dword ptr [0x11bf86c]: * 4.0: a whole fade in 0.25 s
    "8b4304"                    # 0056e7d2 mov eax, dword ptr [ebx + 4]: the visitor's frame number
    "87876c080000"              # 0056e7d5 xchg dword ptr [edi + 0x86c], eax: the stamp
    "2b4304"                    # 0056e7db sub eax, dword ptr [ebx + 4]
    "f7d8"                      # 0056e7de neg eax
    "83f801"                    # 0056e7e0 cmp eax, 1: stepped this frame or the last one?
    "7608"                      # 0056e7e3 jbe 0x56e7ed
    "f30f1005d4a31b01"          # 0056e7e5 movss xmm0, dword ptr [0x11ba3d4]: else (off screen, fogged, new) the target
    "85f6"                      # 0056e7ed test esi, esi
    "7508"                      # 0056e7ef jne 0x56e7f9
    "f30f590568f81b01"          # 0056e7f1 mulss xmm0, dword ptr [0x11bf868]: * -1.0: fading out
    "f30f588768080000"          # 0056e7f9 addss xmm0, dword ptr [edi + 0x868]: the fade's opacity
    "0f57c9"                    # 0056e801 xorps xmm1, xmm1
    "f30f5fc1"                  # 0056e804 maxss xmm0, xmm1
    "f30f5d05d4a31b01"          # 0056e808 minss xmm0, dword ptr [0x11ba3d4]: clamped to 0..1
    "f30f118768080000"          # 0056e810 movss dword ptr [edi + 0x868], xmm0
    "c7877008000046414445"      # 0056e818 mov dword ptr [edi + 0x870], 0x45444146: "FADE", drawn by +0x868
    "0f2fc1"                    # 0056e822 comiss xmm0, xmm1
    "5e"                        # 0056e825 pop esi
    "59"                        # 0056e826 pop ecx
    "0f96c0"                    # 0056e827 setbe al: 0: not drawn
    "c3"                        # 0056e82a ret
) + b"\xcc" * 5
FADE_TARGET = 0x0056E44D      # GameGraphics_UpdateCreatureOpacity's first assert (only logs): room for FadeTarget
FADE_TARGET_ORIG = bytes.fromhex(
    "33c085f60f95c068b01c00006860f41d018974241050e85886320083c40c85c0741c6a005068b01c00006860f41d0168"
    "04f51d016a00e85881320083c418"
)
FADE_TARGET_NEW = bytes.fromhex(
    "89742408"                  # 0056e44d mov dword ptr [esp + 8], esi: what the assert block stored for later
    "eb38"                      # 0056e451 jmp 0x56e48b: over FadeTarget to the second assert
    "228788080000"              # 0056e453 and al, byte ptr [edi + 0x888]: mVisibleToTeam & the mask
    "0fb6f0"                    # 0056e459 movzx esi, al: the target: 0 hidden, else shown
    "8b8f60080000"              # 0056e45c mov ecx, dword ptr [edi + 0x860]: the object's fog query
    "e30b"                      # 0056e462 jecxz 0x56e46f
    "81795ca0000000"            # 0056e464 cmp dword ptr [ecx + 0x5c], 0xa0: the texture (0-255) against 160
    "f5"                        # 0056e46b cmc
    "83d600"                    # 0056e46c adc esi, 0: lit: shown too
    "c3"                        # 0056e46f ret
    "6a00"                      # 0056e470 push 0: LocalViewAsShipped (COLL3D): al = 1 when FadeStep leaves the object
    "e8b9e80f00"                # 0056e472 call 0x66cd30: GameClient_GetLocalPlayer(0): the player or 0, no assert
    "59"                        # 0056e477 pop ecx
    "85c0"                      # 0056e478 test eax, eax: no local player (the front end): as shipped
    "7408"                      # 0056e47a je 0x56e484
    "50"                        # 0056e47c push eax
    "e8be3b3a00"                # 0056e47d call 0x912040: LabsPlayer_IsObserver: observers as shipped
    "59"                        # 0056e482 pop ecx
    "c3"                        # 0056e483 ret
    "b001"                      # 0056e484 mov al, 1
    "c3"                        # 0056e486 ret
) + b"\xcc" * 4
FADE_HOOK = 0x00576256        # GameGraphics_UpdateVisibleObject: the fogged test (flag 1 and fowControlsObjectVisibility)
FADE_HOOK_ORIG = bytes.fromhex("f6c101740d80b8cd020000000f85e6000000")
FADE_HOOK_NEW = bytes.fromhex(
    "e80f85ffff"                # 00576256 call 0x56e76a: FadeStep
    "84c0"                      # 0057625b test al, al: as shipped from here: grass or stealth 0.5
    "0f85eb000000"              # 0057625d jne 0x57634e: not drawn
    "90"                        # 00576263 nop
    "90"                        # 00576264 nop
    "90"                        # 00576265 nop
    "90"                        # 00576266 nop
    "90"                        # 00576267 nop
)
FADE_FRONT = 0x0056E4DB       # GameGraphics_UpdateCreatureOpacity after its asserts, up to the normal materials (0x0056E568)
FADE_FRONT_ORIG = bytes.fromhex(
    "e8b00b380050e8dab43800ddd88b86c408000083c40485c0741680b8741e000000750980b8751e0000007404b001eb02"
    "32c0d9866c080000f30f10442444f30f10155c5b3901d99e70080000d98664080000f30f11866c080000d99e68080000"
    "84c074030f28c2f30f100d64061e010f2fc8f30f11866408000076030f28c10f2fc257f30f118664080000765e"
)
FADE_FRONT_NEW = bytes.fromhex(
    "8b86c4080000"              # 0056e4db mov eax, dword ptr [esi + 0x8c4]: the blackboard
    "85c0"                      # 0056e4e1 test eax, eax: no noun
    "740b"                      # 0056e4e3 je 0x56e4f0
    "6683b8741e000000"          # 0056e4e5 cmp word ptr [eax + 0x1e74], 0: mStealthed or mbInGrass
    "0f95c0"                    # 0056e4ed setne al
    "f30f10442444"              # 0056e4f0 movss xmm0, dword ptr [esp + 0x44]: the fade as given (the fog texture)
    "f30f10155c5b3901"          # 0056e4f6 movss xmm2, dword ptr [0x1395b5c]: 0.5
    "81be7008000046414445"      # 0056e4fe cmp dword ptr [esi + 0x870], 0x45444146: an enemy creature FadeStep owns?
    "7528"                      # 0056e508 jne 0x56e532
    "f30f108668080000"          # 0056e50a movss xmm0, dword ptr [esi + 0x868]: its fade's opacity
    "f30f59c0"                  # 0056e512 mulss xmm0, xmm0: squared: the glass grows in evenly to the eye
    "57"                        # 0056e516 push edi
    "84c0"                      # 0056e517 test al, al: as shipped from here: grass or stealth 0.5
    "7408"                      # 0056e519 je 0x56e523
    "f30f5d05ec103401"          # 0056e51b minss xmm0, dword ptr [0x13410ec]: grass or stealth: at most the shipped 0.375
    "0f2f05d4a31b01"            # 0056e523 comiss xmm0, dword ptr [0x11ba3d4]: whole:
    "0f8338000000"              # 0056e52a jae 0x56e568: the normal materials
    "eb29"                      # 0056e530 jmp 0x56e55b
    "84c0"                      # 0056e532 test al, al: as shipped from here: grass or stealth 0.5
    "7403"                      # 0056e534 je 0x56e539
    "0f28c2"                    # 0056e536 movaps xmm0, xmm2
    "f30f5f0564061e01"          # 0056e539 maxss xmm0, dword ptr [0x11e0664]: at least 0.25
    "57"                        # 0056e541 push edi
    "0f2fc2"                    # 0056e542 comiss xmm0, xmm2
    "0f871d000000"              # 0056e545 ja 0x56e568: above 0.5: the normal materials
    "f30f590564061e01"          # 0056e54b mulss xmm0, dword ptr [0x11e0664]: 0.25 * opacity + 0.25
    "f30f580564061e01"          # 0056e553 addss xmm0, dword ptr [0x11e0664]
    "f30f118664080000"          # 0056e55b movss dword ptr [esi + 0x864], xmm0: the glass material's parameter
    "e95e000000"                # 0056e563 jmp 0x56e5c6: labsHeroStealth
)
FADE_PARAM = 0x0056E706       # the glass material's parameter: as shipped 0.25 * [+0x864] + 0.25, now [+0x864] itself
FADE_PARAM_ORIG = bytes.fromhex("f30f108e64080000f30f590d64061e01f30f580d64061e01")
FADE_PARAM_NEW = bytes.fromhex("f30f108e64080000") + b"\x90" * 16  # movss xmm1,[esi+0x864]
FADE_SITES = ((FADE_APPLY, FADE_APPLY_ORIG, FADE_APPLY_NEW, "ApplyCreatureOpacity and its padding"),
              (FADE_TARGET, FADE_TARGET_ORIG, FADE_TARGET_NEW, "UpdateCreatureOpacity's first assert"),
              (FADE_HOOK, FADE_HOOK_ORIG, FADE_HOOK_NEW, "UpdateVisibleObject's fogged test"),
              (FADE_FRONT, FADE_FRONT_ORIG, FADE_FRONT_NEW, "UpdateCreatureOpacity's fade"),
              (FADE_PARAM, FADE_PARAM_ORIG, FADE_PARAM_NEW, "UpdateCreatureOpacity's glass parameter"))
RATING_CAVE = 0x011AB170                  # in .text's slack after the map-name cave (0x011AB140, 45 bytes)
RATING_LABEL = "Rating "                  # before the number
RATING_LABEL_VA = 0x01C00080              # in .tls's slack after the map key (0x01C00040-0x01C0007F)
RATING_LABEL_ROOM = 0x10
RATING_TEXT = 0x01C00090                  # the text the cave builds backwards from its NUL at RATING_TEXT_END
RATING_TEXT_ROOM = 0x30
RATING_TEXT_END = RATING_TEXT + RATING_TEXT_ROOM - 2


def rel32(frm, to):
    """The rel32 of a jmp/call whose next instruction is at `frm`."""
    return ((to - frm) & 0xFFFFFFFF).to_bytes(4, "little")


def rating_cave_code():
    """The rating cave. Entry RATING_CAVE (the second site): mov ebp,7, then the text routine at RATING_CAVE+5 (the
    first site): ebx = L"Rating <n>" when the local user's DMAP[0x00070037] is above 0, else the empty string; every
    other register is kept (pushad, ebx written into its slot)."""
    a = RATING_CAVE
    c = bytearray()

    def emit(hexs, *tail):
        c.extend(bytes.fromhex(hexs))
        for t in tail:
            c.extend(t)

    emit("bd07000000")                                        # mov ebp,7        (the second site's instruction)
    emit("60")                                                # text: pushad
    emit("6a00" "6a00")                                       # push 0; push 0   ; [esp] = the int64 value
    emit("bb", EMPTY_WSTRING.to_bytes(4, "little"))           # mov ebx,empty
    emit("8b35", PLATFORM_PTR.to_bytes(4, "little"))          # mov esi,[platform]
    emit("8b06" "8bce" "ff90e4000000")                        # mov eax,[esi]; mov ecx,esi; call [eax+0xE4] ; edx:eax = local Blaze id
    emit("8b4e18" "8b8998040000")                             # mov ecx,[esi+0x18]; mov ecx,[ecx+0x498]    ; the user manager
    emit("85c9" "74")                                         # test ecx,ecx; jz done
    j1 = len(c); c.append(0)
    emit("52" "50" "e8")                                      # push edx; push eax; call FindUserByBlazeId
    c.extend(rel32(a + len(c) + 4, FIND_USER))
    emit("85c0" "74")                                         # test eax,eax; jz done
    j2 = len(c); c.append(0)
    emit("8bc8" "54")                                         # mov ecx,eax; push esp (&value)
    emit("6a", bytes([RATING_KEY]))                           # push 0x37
    emit("6a07" "e8")                                         # push 7; call GetExtendedDataValue
    c.extend(rel32(a + len(c) + 4, GET_EXT_VALUE))
    emit("84c0" "74")                                         # test al,al; jz done
    j3 = len(c); c.append(0)
    emit("8b0424" "85c0" "7e")                                # mov eax,[esp]; test eax,eax; jle done
    j4 = len(c); c.append(0)
    emit("bb", RATING_TEXT_END.to_bytes(4, "little"))         # mov ebx,the NUL
    emit("6a0a" "59")                                         # push 10; pop ecx
    d = len(c)
    emit("33d2" "f7f1" "83c230" "4b4b" "668913" "85c0" "75")  # d: xor edx,edx; div ecx; add edx,'0'; ebx-=2; [ebx]=dx; jnz d
    c.append((d - (len(c) + 1)) & 0xFF)
    emit("6a", bytes([len(RATING_LABEL)]), bytes.fromhex("59"))  # push len; pop ecx
    p = len(c)
    emit("4b4b" "668b044d", (RATING_LABEL_VA - 2).to_bytes(4, "little"))  # p: ebx-=2; mov ax,[ecx*2+label-2]
    emit("668903" "e2")                                       # mov [ebx],ax; loop p
    c.append((p - (len(c) + 1)) & 0xFF)
    done = len(c)
    for j in (j1, j2, j3, j4):
        c[j] = done - (j + 1)
    emit("83c408" "895c2410" "61" "c3")                       # done: add esp,8; mov [esp+0x10],ebx; popad; ret
    return bytes(c)


RATING_CAVE_CODE = rating_cave_code()
RATING_SITE1_NEW = (b"\xe8" + rel32(RATING_SITE1 + 5, RATING_CAVE + 5)   # call text
                    + bytes.fromhex("895c245c" "6a07" "59" "894c2458"))  # mov [esp+0x5c],ebx; push 7; pop ecx; mov [esp+0x58],ecx
RATING_SITE2_NEW = b"\xe8" + rel32(RATING_SITE2 + 5, RATING_CAVE)       # call mov ebp,7 + text


def wide(text):
    """A NUL-terminated UTF-16LE string."""
    return (text + "\0").encode("utf-16-le")


class PatchError(Exception):
    """The exe isn't the expected build, or the options don't fit the profile."""


# --- EXESECT: the section .dgx, appended after .rsrc, for code and data that no longer fit .text's slack
DGX_NAME = b".dgx"
DGX_VA = 0x01C84000            # the untouched exe's SizeOfImage: .rsrc (0x01C01000, 0x82338 bytes) ends in the page before
DGX_SIZE = 0x1000              # VirtualSize = SizeOfRawData: one page; it may grow by whole pages, no piece ever moves
DGX_CHARACTERISTICS = 0x60000020  # IMAGE_SCN_CNT_CODE | MEM_EXECUTE | MEM_READ, as .text's: not writable
DGX_MAGIC = b"DGX\0" + (1).to_bytes(4, "little")  # the section's first bytes: its name and the layout's version 1
# Every piece's fixed place in .dgx: (name, offset from DGX_VA, room in bytes). Append-only: a new piece goes after the
# last one (16-byte aligned), and a piece that has shipped never moves or shrinks, so the addresses the game's code is
# patched to reach stay where they are. exepatch's dgxLayout is the same table (both test suites pin it).
DGX_LAYOUT = (
    ("header", 0x000, 0x010),      # DGX_MAGIC
    ("draggrab", 0x010, 0x3F0),    # DRAGGRAB1: drag_grab_code() (452 bytes: the cave, the spectator helper, eps2)
    ("options", 0x400, 0x100),     # DRAGGRAB2b, FPSCAP: the gameplay table of exes patched by an older setup (13 or 16 entries); retired by HUDSCALE2 (options2): reserved, zero bytes
    ("unused500", 0x500, 0x080),   # CLOCKFIX's room until FPSCAP2 removed the frame clock fix: reserved, zero bytes
    ("fpscap", 0x580, 0x100),      # FPSCAP: fps_cap_code() (104 bytes of code, the 8-entry table at +0x70; 144 bytes)
    ("framepace", 0x680, 0x110),   # FPSCAP2: frame_pace_code() (258 bytes of code, the margin at +0x104; 264 bytes)
    ("pausekey", 0x790, 0x060),    # PAUSE2: pause_key_code() (the Pause key; 87 bytes)
    ("pausemenu", 0x7F0, 0x060),   # PAUSE2: pause_menu_code() (the menu's action 6; 87 bytes)
    ("afkhold", 0x850, 0x040),     # PAUSE2: afk_hold_code() (no AFK kick while paused; 43 bytes)
    ("pauseline", 0x890, 0x140),   # PAUSE2c: pause_line_code() (the paused line; 293 bytes)
    ("options2", 0x9D0, 0x280),    # HUDSCALE2: drag_options_piece() (the 19-entry gameplay table, then the names; 275 bytes)
    ("monitor", 0xC50, 0x200),     # MONITORSEL: monitor_code() (five entries: size, place, work area, two mode getters)
    ("frontfit", 0xE50, 0x100),    # FRONTFIT: front_fit_code() (the front end's window fits the work area)
    ("rankpips", 0xF50, 0x030),    # MOD7: rank_pips_code() (the ability bar's pips, the head; 45 bytes)
    ("rankgate_r", 0xF80, 0x040),  # MOD5a: rank_gate_r_code() (R's rank cap; 46 bytes)
    ("rankgate_qwe", 0xFC0, 0x020),  # MOD5a: rank_gate_q_code() (Q/W/E's rank cap; 21 bytes; room 0x40 until MOD7)
    ("rankpips_tail", 0xFE0, 0x020),  # MOD7: rank_pips_tail_code() (the ability bar's pips, the tail; 29 bytes)
)
# The second page, there only with the shopsets patch (ITEMSETS4), so an exe without it keeps the bytes it had before;
# exepatch's dgxPage2 is the same table. The room from 0x1800 on is another package's (M47).
DGX_SIZE_SHOPSETS = 0x2000
DGX_PAGE2 = (
    ("shopnoun", 0x1000, 0x040),   # shop_noun_code() (the played shaper's Noun)
    ("shopsets", 0x1040, 0x280),   # shop_sets_code() (OnResultClicked: builds, headings, characters, items)
    ("shopname", 0x12C0, 0x080),   # shop_name_code() (OnSearchSubmit: the Noun's name; the member's name at +0x78)
)
SECURITY_DIR = 4                   # IMAGE_DIRECTORY_ENTRY_SECURITY: EA's Authenticode certificate, at the file's end


def dgx_piece(name):
    """(VA, room) of a piece of .dgx's layout."""
    for piece, offset, room in DGX_LAYOUT + DGX_PAGE2:
        if piece == name:
            return DGX_VA + offset, room
    raise PatchError(f"no piece {name!r} in .dgx's layout")


def _pe_fields(data):
    """The offsets of IMAGE_FILE_HEADER and the optional header, and the section headers as
    (header offset, name, VirtualSize, VirtualAddress, SizeOfRawData, PointerToRawData)."""
    u16 = lambda o: int.from_bytes(data[o:o + 2], "little")  # noqa: E731
    u32 = lambda o: int.from_bytes(data[o:o + 4], "little")  # noqa: E731
    if len(data) < 0x40 or data[:2] != b"MZ":
        raise PatchError("not a PE file (no MZ header)")
    fh = u32(0x3C) + 4
    if data[fh - 4:fh] != b"PE\0\0":
        raise PatchError("not a PE file (no PE signature)")
    opt = fh + 20
    table = opt + u16(fh + 16)
    secs = []
    for i in range(u16(fh + 2)):
        h = table + 40 * i
        secs.append((h, bytes(data[h:h + 8]).rstrip(b"\0"), u32(h + 8), u32(h + 12), u32(h + 16), u32(h + 20)))
    return fh, opt, secs


def add_dgx_section(orig, size=DGX_SIZE):
    """The exe's bytes with the empty section .dgx appended (the patches place its pieces): a sixth section header
    in the free slot after the fifth, VirtualAddress DGX_VA - ImageBase (the untouched SizeOfImage), its raw data
    after the file's end aligned to the file alignment (0x200), so EA's certificate stays where it is, unused;
    SizeOfImage and SizeOfCode raised by `size`; the security directory zeroed (the certificate no longer ends the
    file and has been invalid since the first patch: the file now says it is unsigned). The PE checksum stays as
    shipped (stale, as after every other patch: the loader checks it only for drivers)."""
    data = bytearray(orig)
    fh, opt, secs = _pe_fields(data)
    u32 = lambda o: int.from_bytes(data[o:o + 4], "little")  # noqa: E731

    def put(o, v, n=4):
        data[o:o + n] = v.to_bytes(n, "little")

    size_of_image, size_of_headers = u32(opt + 56), u32(opt + 60)
    if (len(secs) != 5 or int.from_bytes(data[opt:opt + 2], "little") != 0x10B or u32(opt + 32) != 0x1000
            or u32(opt + 36) != 0x200 or size_of_image != DGX_VA - IMAGE_BASE or any(s[1] == DGX_NAME for s in secs)):
        raise PatchError(f"unexpected PE header for .dgx ({len(secs)} sections, SizeOfImage {size_of_image:#x}; "
                         "wrong build, or not the untouched exe?)")
    if max((va + vsize + 0xFFF) & ~0xFFF for _h, _n, vsize, va, _rs, _rp in secs) != size_of_image:
        raise PatchError("the last section doesn't end at SizeOfImage (wrong build?)")
    slot = secs[-1][0] + 40
    if slot + 40 > size_of_headers or any(data[slot:slot + 40]):
        raise PatchError("no free section header after the last one (wrong build?)")
    raw_end = max(rp + rs for _h, _n, _vs, _va, rs, rp in secs)
    sec_dir = opt + 96 + 8 * SECURITY_DIR
    cert_at, cert_len = u32(sec_dir), u32(sec_dir + 4)
    if (cert_at or cert_len) and (cert_at < raw_end or cert_at + cert_len != len(data)):
        raise PatchError(f"the certificate ({cert_at:#x}, {cert_len:#x} bytes) doesn't end the file (wrong build?)")
    if len(data) < raw_end:
        raise PatchError("the file ends before its last section's raw data (truncated?)")
    put(sec_dir, 0)
    put(sec_dir + 4, 0)
    raw = (len(data) + 0x1FF) & ~0x1FF
    data += bytes(raw - len(data) + size)
    data[slot:slot + 8] = DGX_NAME.ljust(8, b"\0")
    put(slot + 8, size)                   # VirtualSize
    put(slot + 12, DGX_VA - IMAGE_BASE)       # VirtualAddress
    put(slot + 16, size)                  # SizeOfRawData
    put(slot + 20, raw)                       # PointerToRawData (relocations, line numbers: none)
    put(slot + 36, DGX_CHARACTERISTICS)
    put(fh + 2, len(secs) + 1, 2)             # NumberOfSections
    put(opt + 56, size_of_image + size)   # SizeOfImage
    put(opt + 4, u32(opt + 4) + size)     # SizeOfCode
    return bytes(data)


def dgx_place(data, piece, blob):
    """Write `blob` at its piece's fixed place in .dgx (data: a bytearray of an exe that has the section; the room must
    still be empty) and return its VA. The API for patches whose code or data no longer fit .text's slack: declare the
    piece in DGX_LAYOUT (and exepatch's dgxLayout), build its bytes for dgx_piece(name)'s VA, place them."""
    va, room = dgx_piece(piece)
    if len(blob) > room:
        raise PatchError(f".dgx's {piece} piece has room for {room} bytes, not {len(blob)}")
    _fh, _opt, secs = _pe_fields(data)
    sec = next((s for s in secs if s[1] == DGX_NAME), None)
    if sec is None or sec[3] != DGX_VA - IMAGE_BASE or sec[4] < DGX_SIZE:
        raise PatchError(f"{piece} needs the section .dgx (--dgx on)")
    at = sec[5] + va - DGX_VA
    if va - DGX_VA + len(blob) > sec[4] or at + len(blob) > len(data):
        raise PatchError(f".dgx's {piece} piece is beyond the end of the file")
    if any(data[at:at + len(blob)]):
        raise PatchError(f".dgx's {piece} piece is written already")
    data[at:at + len(blob)] = blob
    return va


# --- DRAGGRAB1: a grab-style middle-mouse drag scroll, switched in the game by the preference OptionDragGrab
# GameplayControls_UpdateEdgeAndDragScroll (0x00697D80) runs the joystick while trigger 0xA686879F (the middle button)
# is down. Its frame at the hook (sub esp,0x40; push ebx; push ebp): ebx = the camera, [esp+0x08] = dx and [esp+0x4C] =
# dy (both 0 here) for SPGearsCamera_AddTranslateInput, the byte [esp+0x18] = the "trigger down" flag the epilogue
# hands to SetDragScrollActive.
DRAG_HOOK = 0x00697EB8                    # the joystick's first instructions (12 bytes): jmp into .dgx + 7 nops
DRAG_HOOK_ORIG = bytes.fromhex("803ddd7f970100" "c644241801")  # cmp byte [0x01977FDD],0; mov byte [esp+0x18],1
DRAG_RESUME = 0x00697EC4                  # jne 0x00697ED5 (later frames) / the first frame's SetDragScrollActive(1)
DRAG_NO_MOVE = 0x006980B5                 # the shared "no move" path (the joystick's first frame and dead zone)
DRAG_MOVED = 0x0069810B                   # the shared "moved" path: stopwatch, end a temporary lock, mode-6 translate
DRAG_SPEC_SITES = ((0x00697D3C, bytes.fromhex("e8cf52fdff")),  # SetDragScrollActive(0): call IsSpectating
                   (0x006981A0, bytes.fromhex("e86b4efdff")))  # the no-camera path: call IsSpectating
DRAG_ACTIVE = 0x01977FDD                  # byte: a drag is active (SetDragScrollActive)
APPPREFS = 0x01BA4118                     # the AppPrefs object
APPPREFS_GETBOOL = 0x00A83800             # thiscall (key), ret 4; a missing key is false
DRAG_GRAB_KEY = 0x14958012                # FNV-1 of "optiondraggrab" (the key OptionDragGrab)
SET_DRAG_ACTIVE = 0x00697CC0              # GameplayControls_SetDragScrollActive(bool), cdecl
GET_CURSOR_GROUND = 0x006993A0            # GameplayControls_GetCursorGroundPoint(out, fromMinimap), cdecl
CAMERA_MANAGER = 0x00A6F910               # returns [0x01BA40C0]; its slot +0x6C, then +0x1C: the viewer
VIEWER_GET_CURSOR_RAY = 0x00A6B670        # thiscall viewer (start*, end*), ret 8: the cursor's ray (x, y, z each)
IS_SPECTATING = 0x0066D010                # the observer test before the cursor's jump back
LOOK_AT_CURRENT = 0x013F5724              # SPGearsCamera's look-at point, current (x, y, z)
LOOK_AT_TARGET = 0x013F5730               # and target
DRAG_STATE = 0x01C000C0                   # in .tls's slack after the rating text (0x01C00090-0x01C000BF)
DRAG_STATE_ROOM = 0x30
DRAG_G0 = DRAG_STATE                      # the grabbed ground point G0 (x, y, z), set at the drag's start
DRAG_GRAB = DRAG_STATE + 0x0C             # byte: this drag is a grab (the preference read at its start)
DRAG_RAY_START = DRAG_STATE + 0x10        # the cursor ray's start (x, y, z)
DRAG_RAY_END = DRAG_STATE + 0x1C          # and end
DRAG_EPS2 = 1e-6                          # |d|^2 below this (1 mm): the mouse stopped, no move
DRAG_SPEC_OFFSET = 0x1A0                  # the spectator helper's offset in the piece (after the grab step)
DRAG_EPS2_OFFSET = 0x1C0                  # the constant's offset


def drag_grab_code():
    """The draggrab piece of .dgx (at dgx_piece("draggrab")'s VA): the cave the hook jumps to, the spectator helper
    at +DRAG_SPEC_OFFSET and the constant DRAG_EPS2 at +DRAG_EPS2_OFFSET. Its source, as assembled here:

    cave:   cmp byte [DRAG_ACTIVE],0 ; jne later           ; a drag's first frame:
            push DRAG_GRAB_KEY ; mov ecx,[APPPREFS] ; call AppPrefs_GetBool
            mov [DRAG_GRAB],al ; test al,al ; jz shipped    ; the preference, read once per drag
            mov byte [esp+0x18],1 ; push 1 ; call SetDragScrollActive
            push 0 ; push DRAG_G0 ; call GetCursorGroundPoint ; add esp,0xC
            jmp DRAG_NO_MOVE                                ; G0 = the ground point under the cursor
    later:  cmp byte [DRAG_GRAB],0 ; jne grab
    shipped: cmp byte [DRAG_ACTIVE],0 ; mov byte [esp+0x18],1 ; jmp DRAG_RESUME   ; the joystick, as shipped
    grab:   mov byte [esp+0x18],1
            call CameraManager ; ecx = eax ; call [vt+0x6C] ; ecx = eax ; call [vt+0x1C]   ; the viewer
            push DRAG_RAY_END ; push DRAG_RAY_START ; mov ecx,eax ; call Viewer_GetCursorRay
            xmm2 = end.z - start.z ; if 0 or NaN: jmp nomove
            t = (G0.z - start.z) / xmm2                    ; the ray on the plane z = G0.z
            d.x (xmm2) = G0.x - (start.x + t * (end.x - start.x))
            d.y (xmm3) = G0.y - (start.y + t * (end.y - start.y))
            if d.x^2 + d.y^2 <= DRAG_EPS2 (or NaN): jmp nomove     ; the mouse stopped: the camera stops
            if [ebx+0x30] == 6 and [ebx+0x2C] not in (3, 4):        ; the match camera, not following
                current.xy += d ; target.xy += d                     ; no smoothing lag, no overshoot
    zero:   [esp+0x08] = [esp+0x4C] = 0 ; jmp DRAG_MOVED            ; AddTranslateInput adds nothing
    nomove: jmp DRAG_NO_MOVE
    spec:   cmp byte [DRAG_GRAB],0 ; jne +5 ; jmp IsSpectating ; xor eax,eax ; ret   ; a grab: no jump back
    """
    va, _room = dgx_piece("draggrab")
    c = bytearray()
    labels, fixups = {}, []

    def emit(hexs, *tail):
        c.extend(bytes.fromhex(hexs))
        for t in tail:
            c.extend(t)

    def u32(v):
        return v.to_bytes(4, "little")

    def to(op, target):                       # call/jmp rel32 to an exe address
        emit(op)
        c.extend(rel32(va + len(c) + 4, target))

    def short(op, label):                     # jcc/jmp rel8 to a label in this piece
        emit(op)
        fixups.append((len(c), label, 1))
        c.append(0)

    def near(op, label):                      # jcc rel32 (0f 8x) to a label in this piece
        emit(op)
        fixups.append((len(c), label, 4))
        c.extend(bytes(4))

    def label(name):
        labels[name] = len(c)

    label("cave")
    emit("803d", u32(DRAG_ACTIVE), b"\x00")               # cmp byte [active],0
    short("75", "later")                                   # jne later
    emit("68", u32(DRAG_GRAB_KEY))                         # push key
    emit("8b0d", u32(APPPREFS))                            # mov ecx,[appprefs]
    to("e8", APPPREFS_GETBOOL)                             # call AppPrefs_GetBool
    emit("a2", u32(DRAG_GRAB))                             # mov [grab],al
    emit("84c0")                                           # test al,al
    short("74", "shipped")                                 # jz shipped
    emit("c644241801")                                     # mov byte [esp+0x18],1
    emit("6a01")                                           # push 1
    to("e8", SET_DRAG_ACTIVE)                              # call SetDragScrollActive
    emit("6a00" "68", u32(DRAG_G0))                        # push 0; push G0
    to("e8", GET_CURSOR_GROUND)                            # call GetCursorGroundPoint
    emit("83c40c")                                         # add esp,0xC
    to("e9", DRAG_NO_MOVE)                                 # jmp no-move
    label("later")
    emit("803d", u32(DRAG_GRAB), b"\x00")                  # cmp byte [grab],0
    short("75", "grab")                                    # jne grab
    label("shipped")
    c.extend(DRAG_HOOK_ORIG)                               # the two hooked instructions
    to("e9", DRAG_RESUME)                                  # jmp resume
    label("grab")
    emit("c644241801")                                     # mov byte [esp+0x18],1
    to("e8", CAMERA_MANAGER)                               # call CameraManager
    emit("8b10" "8bc8" "ff526c")                           # mov edx,[eax]; mov ecx,eax; call [edx+0x6c]
    emit("8b10" "8bc8" "ff521c")                           # mov edx,[eax]; mov ecx,eax; call [edx+0x1c]: viewer
    emit("68", u32(DRAG_RAY_END), b"\x68", u32(DRAG_RAY_START))  # push end; push start
    emit("8bc8")                                           # mov ecx,eax
    to("e8", VIEWER_GET_CURSOR_RAY)                        # call Viewer_GetCursorRay
    emit("f30f1015", u32(DRAG_RAY_END + 8))                # movss xmm2,[end.z]
    emit("f30f5c15", u32(DRAG_RAY_START + 8))              # subss xmm2,[start.z]
    emit("0f57db" "0f2ed3")                                # xorps xmm3,xmm3; ucomiss xmm2,xmm3
    near("0f8a", "nomove")                                 # jp nomove
    near("0f84", "nomove")                                 # jz nomove
    emit("f30f1005", u32(DRAG_G0 + 8))                     # movss xmm0,[G0.z]
    emit("f30f5c05", u32(DRAG_RAY_START + 8))              # subss xmm0,[start.z]
    emit("f30f5ec2")                                       # divss xmm0,xmm2: t
    for axis, (g0_reg, sub) in enumerate((("15", "d1"), ("1d", "d9"))):  # x into xmm2, y into xmm3
        emit("f30f100d", u32(DRAG_RAY_END + 4 * axis))     # movss xmm1,[end]
        emit("f30f5c0d", u32(DRAG_RAY_START + 4 * axis))   # subss xmm1,[start]
        emit("f30f59c8")                                   # mulss xmm1,xmm0
        emit("f30f580d", u32(DRAG_RAY_START + 4 * axis))   # addss xmm1,[start]: G
        emit("f30f10" + g0_reg, u32(DRAG_G0 + 4 * axis))   # movss xmm2|xmm3,[G0]
        emit("f30f5c" + sub)                               # subss xmm2|xmm3,xmm1: d
    emit("0f28c2" "f30f59c2")                              # movaps xmm0,xmm2; mulss xmm0,xmm2
    emit("0f28cb" "f30f59cb")                              # movaps xmm1,xmm3; mulss xmm1,xmm3
    emit("f30f58c1")                                       # addss xmm0,xmm1
    emit("0f2f05", u32(va + DRAG_EPS2_OFFSET))             # comiss xmm0,[eps2]
    short("76", "nomove")                                  # jbe nomove
    emit("837b3006")                                       # cmp dword [ebx+0x30],6
    short("75", "zero")                                    # jne zero
    emit("8b432c" "83f803")                                # mov eax,[ebx+0x2c]; cmp eax,3
    short("74", "zero")                                    # je zero
    emit("83f804")                                         # cmp eax,4
    short("74", "zero")                                    # je zero
    for point in (LOOK_AT_CURRENT, LOOK_AT_TARGET):
        for axis, reg in ((0, "c2"), (1, "c3")):
            emit("f30f1005", u32(point + 4 * axis))        # movss xmm0,[p]
            emit("f30f58" + reg)                           # addss xmm0,xmm2|xmm3
            emit("f30f1105", u32(point + 4 * axis))        # movss [p],xmm0
    label("zero")
    emit("33c0" "89442408" "8944244c")                     # xor eax,eax; mov [esp+8],eax; mov [esp+0x4c],eax
    to("e9", DRAG_MOVED)                                   # jmp moved
    label("nomove")
    to("e9", DRAG_NO_MOVE)                                 # jmp no-move
    for at, name, size in fixups:
        rel = labels[name] - (at + size)
        if size == 1 and not -128 <= rel <= 127:
            raise PatchError(f"draggrab: short jump to {name} out of range")
        c[at:at + size] = (rel & (1 << 8 * size) - 1).to_bytes(size, "little")
    if len(c) > DRAG_SPEC_OFFSET:
        raise PatchError(f"draggrab: the cave ({len(c)} bytes) runs into the spectator helper")
    c.extend(bytes(DRAG_SPEC_OFFSET - len(c)))
    emit("803d", u32(DRAG_GRAB), b"\x00")                  # spec: cmp byte [grab],0
    emit("7505")                                           # jne +5
    to("e9", IS_SPECTATING)                                # jmp IsSpectating
    emit("33c0" "c3")                                      # xor eax,eax; ret
    c.extend(bytes(DRAG_EPS2_OFFSET - len(c)))
    c.extend(struct.pack("<f", DRAG_EPS2))
    return bytes(c)


def drag_grab_sites():
    """((VA, original bytes, patched bytes), ...): the hook and the two spectator sites."""
    va, _room = dgx_piece("draggrab")
    hook = b"\xe9" + rel32(DRAG_HOOK + 5, va) + b"\x90" * (len(DRAG_HOOK_ORIG) - 5)
    sites = [(DRAG_HOOK, DRAG_HOOK_ORIG, hook)]
    for site, orig in DRAG_SPEC_SITES:
        sites.append((site, orig, b"\xe8" + rel32(site + 5, va + DRAG_SPEC_OFFSET)))
    return tuple(sites)


# The gameplay options' table, copied into .dgx with more entries: OptionDragGrab (the Options menu's grab-style drag
# scroll, DRAGGRAB2b), OptionFpsCapBit0..2 (its frame rate limit, FPSCAP) and OptionHudScaleBit0..2 (its HUD scale,
# HUDSCALE2). Since HUDSCALE2 the copy is .dgx's options2 piece; the options piece (0x01C84400, 16 entries at most: the
# loops' bound was an imm8) is what exes patched by an older setup read, and is no longer written.
OPT_TABLE = 0x011D1988                    # 12 x {u32 FNV-1 of the lower-case name, char *name}, OptionFilterProfanity..
OPT_TABLE_SIZE = 12 * 8
OPT_TABLE_FIRST = (0x90FBF794).to_bytes(4, "little")  # its first hash: FNV-1 of "optionfilterprofanity"
# The added entries' names, in the table's order; their text follows the table in the piece (each NUL-terminated).
# Append-only: a new option goes at the end (its config option in patch_config.py's GAME_OPTIONS, the same order).
OPT_NAMES = (b"OptionDragGrab", b"OptionFpsCapBit0", b"OptionFpsCapBit1", b"OptionFpsCapBit2",
             b"OptionHudScaleBit0", b"OptionHudScaleBit1", b"OptionHudScaleBit2")
OPT_ENTRIES = 12 + len(OPT_NAMES)         # 19; the room (0x280) holds 32 entries and 384 bytes of names
OPT_PIECE_SIZE = OPT_ENTRIES * 8 + sum(len(n) + 1 for n in OPT_NAMES)
OPT_OLD_TABLE = 0x01C84400                # the options piece's VA: the readers' target in an exe of an older setup


def fnv1(name):
    """FNV-1 (32 bit) of the lower-case name: the options' keys."""
    h = 0x811C9DC5
    for ch in name.lower():
        h = ((h * 0x01000193) & 0xFFFFFFFF) ^ ch
    return h


def drag_options_piece(table):
    """The options2 piece of .dgx: `table` (EA's 12 entries, read from the exe being patched), an entry
    {FNV-1 of the name, the name's VA} for each of OPT_NAMES, then the names, each NUL-terminated, right after the
    table."""
    va, _room = dgx_piece("options2")
    if len(table) != OPT_TABLE_SIZE:
        raise PatchError(f"options table: {len(table)} bytes, expected {OPT_TABLE_SIZE}")
    blob = bytearray(table)
    at = va + OPT_ENTRIES * 8
    for name in OPT_NAMES:
        blob += struct.pack("<II", fnv1(name), at)
        at += len(name) + 1
    for name in OPT_NAMES:
        blob += name + b"\0"
    return bytes(blob)


def drag_options_sites():
    """((VA, original bytes, patched bytes), ...): the eight sites in OptionsUI_GetGameSettings (0x004D3F90) and
    OptionsUI_SaveSettings (0x004D60C0) that make both walk the options2 piece's OPT_ENTRIES entries. As shipped each
    loop runs its index from 0 (`xor reg,reg`) by 8 to `cmp reg,0x60; jb top`, reading [reg+0x011D1988] and
    [reg+0x011D198C]; the compare's immediate is a signed byte, so a bound past 0x7F (16 entries) can't be written in
    place. So the index now runs from -8 * OPT_ENTRIES up to 0: `mov reg,-8n` in the init's room (EA's `xor` and the
    alignment padding after it), the readers' displacements are the table's end (piece + 8n, + 4) and the bound is
    `cmp reg,0; jl top` (the same lengths). Nothing else reads the index: GetGameSettings writes edi (mov edi,5) before
    its next read, SaveSettings pops ebp."""
    va, _room = dgx_piece("options2")
    end = va + OPT_ENTRIES * 8
    start = struct.pack("<i", -OPT_ENTRIES * 8)
    mov = lambda op, disp: bytes.fromhex(op) + struct.pack("<I", disp)  # noqa: E731
    return (
        (0x004D4065, bytes.fromhex("33ff" "eb07" "8da42400000000"),       # xor edi,edi; jmp 0x004D4070; lea esp,[esp]
         b"\xbf" + start + bytes.fromhex("660f1f440000")),                # -> mov edi,-8n; nop (6 bytes)
        (0x004D4070, mov("8bb7", OPT_TABLE), mov("8bb7", end)),           # mov esi,[edi+table]      (hash)
        (0x004D40AC, mov("8b87", OPT_TABLE + 4), mov("8b87", end + 4)),   # mov eax,[edi+table+4]    (name)
        (0x004D414E, bytes.fromhex("83ff60" "0f8219ffffff"),              # cmp edi,0x60; jb 0x004D4070
         bytes.fromhex("83ff00" "0f8c19ffffff")),                         # -> cmp edi,0; jl
        (0x004D669A, bytes.fromhex("33ed" "8d642400"),                    # xor ebp,ebp; lea esp,[esp]
         b"\xbd" + start + b"\x90"),                                      # -> mov ebp,-8n; nop
        (0x004D66A0, mov("8b95", OPT_TABLE + 4), mov("8b95", end + 4)),   # mov edx,[ebp+table+4]    (name)
        (0x004D66A6, mov("8b8d", OPT_TABLE), mov("8b8d", end)),           # mov ecx,[ebp+table]      (hash)
        (0x004D66BE, bytes.fromhex("83fd60" "72dd"),                      # cmp ebp,0x60; jb 0x004D66A0
         bytes.fromhex("83fd00" "7cdd")),                                 # -> cmp ebp,0; jl
    )


def drag_options_old_sites():
    """The readers and bounds as an older setup patched them (the options piece at OPT_OLD_TABLE; inits as shipped):
    ((VA, (accepted bytes, ...)), ...). v0.25.2's setup bounded 13 entries (`cmp reg,0x68; jb`), FPSCAP's 16
    (`cmp reg,0x7F; jbe`)."""
    mov = lambda op, disp: bytes.fromhex(op) + struct.pack("<I", disp)  # noqa: E731
    return (
        (0x004D4065, (bytes.fromhex("33ff" "eb07" "8da42400000000"),)),
        (0x004D4070, (mov("8bb7", OPT_OLD_TABLE),)),
        (0x004D40AC, (mov("8b87", OPT_OLD_TABLE + 4),)),
        (0x004D414E, (bytes.fromhex("83ff68" "0f8219ffffff"), bytes.fromhex("83ff7f" "0f8619ffffff"))),
        (0x004D669A, (bytes.fromhex("33ed" "8d642400"),)),
        (0x004D66A0, (mov("8b95", OPT_OLD_TABLE + 4),)),
        (0x004D66A6, (mov("8b8d", OPT_OLD_TABLE),)),
        (0x004D66BE, (bytes.fromhex("83fd68" "72dd"), bytes.fromhex("83fd7f" "76dd"))),
    )


# --- FPSCAP: the frame rate limit the player picks in the Options menu (60, 100, 120, 144, 165, 240)
# MainLoop_LimitFrameRate (0x006B1A50, called by MainLoop_RunFrame at 0x006B1BD2 with app +0x24 and +0x20) takes a
# non-zero app +0x24 as the foreground's cap (0x01978A78, 100 as shipped) and sleeps (uint)(1000 / cap - elapsed) whole
# milliseconds. The Options menu stores the choice as three booleans, OptionFpsCapBit0..2 (a 3-bit code, all off =
# 100: patch_config.py's GAME_OPTIONS, the table entries above, client_ui/options/FpsCapOption.as). The site, the
# frame's call of SP_GetMessageManager right after the frame clock, calls .dgx's fpscap piece instead, which every 32nd
# frame (AppSystem +0x1D8, the frame count) reads the three app properties and writes the choice from its table into
# app +0x24, then jumps on to the getter. Since FPSCAP2 the frame's call of the limiter goes to .dgx's framepace piece
# (FRAME_PACE_*), which holds the foreground's frames at a fixed length; the background's 30 stays the shipped limiter's.
FPS_SITE = 0x006B1C1F                     # call 0x00A6F8C0 (SP_GetMessageManager: mov eax,[0x01BA40A0]; ret)
FPS_SITE_ORIG = bytes.fromhex("e89cdc3b00")
FPS_GETTER = 0x00A6F8C0
FPS_KEYS = tuple(fnv1(b"OptionFpsCapBit%d" % i) for i in range(3))  # 0x44523DFE, 0x44523DFF, 0x44523DFC
FPS_TABLE_OFFSET = 0x70                   # the code -> app +0x24 table's offset in the piece (8 x uint32)
FPS_CHOICES = (100, 60, 120, 144, 165, 240)  # by code; 6 and 7 are unused and give 100's number
# The number written for each choice: the choice itself, which the framepace piece turns into the frame's length.
# (FPSCAP's table 94, 58, 111, 131, 148, 206 made up for the shipped limiter's whole-millisecond sleeps measured from a
# counter the removed frame clock fix left behind; FPSCAP2 replaced both.)
FPS_CAPS = FPS_CHOICES


def fps_cap_code(caps=None):
    """The fpscap piece of .dgx (at dgx_piece("fpscap")'s VA): the code at +0, the table at FPS_TABLE_OFFSET. In the
    hooked frame esi is the app; eax, ecx and edx are free (the getter returns eax, the next instructions set ecx and
    edx). Its source, as assembled here:

        mov eax,[esi+0x28] ; test eax,eax ; jz done          ; the app system
        test byte [eax+0x1D8],0x1F ; jnz done                ; its frame count: every 32nd frame only
        push ebx ; xor ebx,ebx
        push FPS_KEYS[i] ; mov ecx,[APPPREFS] ; call APPPREFS_GETBOOL ; test al,al ; jz +3 ; or bl,1 << i   (i = 0, 1, 2)
        mov eax,[ebx*4+table] ; mov [esi+0x24],eax ; pop ebx ; the foreground's cap
  done: jmp FPS_GETTER                                       ; the replaced call (it returns to the site's next one)

    The table: FPS_CAPS by code, 6 and 7 as 100. A missing app property reads false (code 0)."""
    va, _room = dgx_piece("fpscap")
    caps = caps or FPS_CAPS
    bits = b""
    for i, key in enumerate(FPS_KEYS):
        bits += (b"\x68" + struct.pack("<I", key) + b"\x8b\x0d" + struct.pack("<I", APPPREFS) + b"\xe8\0\0\0\0"
                 + bytes.fromhex("84c0" "7403" "80cb") + bytes([1 << i]))
    body = (bytes.fromhex("53" "33db") + bits + b"\x8b\x04\x9d" + struct.pack("<I", va + FPS_TABLE_OFFSET)
            + bytes.fromhex("894624" "5b"))
    head = bytes.fromhex("8b4628" "85c0") + bytes([0x74, 7 + 2 + len(body)])
    head += bytes.fromhex("f680d80100001f") + bytes([0x75, len(body)])
    code = bytearray(head + body)
    for i in range(3):  # the calls' rel32
        at = len(head) + 3 + i * len(bits) // 3 + 5 + 6 + 1
        code[at:at + 4] = rel32(va + at + 4, APPPREFS_GETBOOL)
    code += b"\xe9" + rel32(va + len(code) + 5, FPS_GETTER)
    if len(code) > FPS_TABLE_OFFSET:
        raise PatchError("fpscap: the code runs into its table")
    table = list(caps) + [caps[0]] * (8 - len(caps))
    return bytes(code) + bytes(FPS_TABLE_OFFSET - len(code)) + struct.pack("<8I", *table)


def fps_cap_site():
    """(VA, original bytes, patched bytes): the site's call goes to the piece."""
    va, _room = dgx_piece("fpscap")
    return FPS_SITE, FPS_SITE_ORIG, b"\xe8" + rel32(FPS_SITE + 5, va)


# --- FPSCAP2: the foreground's frames at a fixed length (a deadline on QueryPerformanceCounter)
# MainLoop_RunFrame calls MainLoop_LimitFrameRate at 0x006B1BD2 (cdecl: elapsed ms as a float measured from app +0x10,
# app +0x24, app +0x20; esi = the app), then reads the counter again (0x006B1BDF) for the frame clock, which hands the
# game the frame's whole milliseconds. The shipped limiter sleeps (uint)(1000 / cap - elapsed) whole milliseconds, so a
# frame time that isn't a whole number of ms comes out as alternating sleeps (165: 6 and 7 ms). The site calls .dgx's
# framepace piece instead: in the foreground it waits until the last frame's end + the frame's length, sleeping for
# the bulk and spinning on the counter for the rest; in the background it jumps on to the shipped limiter (30).
FRAME_PACE_SITE = 0x006B1BD2              # call 0x006B1A50 (MainLoop_LimitFrameRate)
FRAME_PACE_SITE_ORIG = bytes.fromhex("e879feffff")
FRAME_LIMITER = 0x006B1A50
FRAME_PACE_STATE = 0x01C001F0             # u64: the counter at the last foreground frame's end (.tls slack, writable)
FRAME_PACE_MARGIN_OFFSET = 0x104          # the float FRAME_PACE_MARGIN's offset in the piece
FRAME_PACE_MARGIN = 0.02                  # ms: a whole-ms frame (100: 10 ms) is held 20 us longer (see the docstring)
FLOAT_1000 = 0x011C4EE8                   # 1000.0f in .rdata (the shipped limiter's)
IAT_GET_FOREGROUND_WINDOW = 0x011AC8A8
IAT_GET_WINDOW_THREAD_PROCESS_ID = 0x011AC89C
IAT_GET_CURRENT_PROCESS_ID = 0x011AC0D4
IAT_QUERY_PERFORMANCE_COUNTER = 0x011AC08C
IAT_SLEEP_EX = 0x011AC214


def _assemble(parts):
    """Bytes from a list of bytes, ("label", name), (jcc opcode byte, name) short jumps and (b"\\x0f\\x8X", name) near
    ones (two passes)."""
    def size(p):
        if isinstance(p, tuple):
            return 0 if p[0] == "label" else 6 if isinstance(p[0], bytes) else 2
        return len(p)
    labels, at = {}, 0
    for p in parts:
        if isinstance(p, tuple) and p[0] == "label":
            labels[p[1]] = at
        at += size(p)
    out = bytearray()
    for p in parts:
        if isinstance(p, tuple) and p[0] == "label":
            continue
        if isinstance(p, tuple) and isinstance(p[0], bytes):
            out += p[0] + struct.pack("<i", labels[p[1]] - (len(out) + 6))
        elif isinstance(p, tuple):
            d = labels[p[1]] - (len(out) + 2)
            if not -128 <= d <= 127:
                raise PatchError(f"framepace: the jump to {p[1]} is too far")
            out += bytes([p[0], d & 0xFF])
        else:
            out += p
    return bytes(out)


def frame_pace_code():
    """The framepace piece of .dgx (at dgx_piece("framepace")'s VA): the code, zeros, FRAME_PACE_MARGIN as a float at
    FRAME_PACE_MARGIN_OFFSET. Called instead of MainLoop_LimitFrameRate with its arguments ([esp+4] elapsed, [esp+8]
    app +0x24 = the foreground's cap, [esp+0xC] app +0x20); esi is the app; it keeps ebx, edi, esi, ebp; MainLoop_RunFrame
    uses no SSE register across the call. Its source, as assembled here:

        push ebx ; push edi ; sub esp,8                         ; [esp] a qword: the process id, then the counter
        call [GetForegroundWindow] ; test eax,eax ; jz shipped
        mov ecx,esp ; push ecx ; push eax ; call [GetWindowThreadProcessId]
        call [GetCurrentProcessId] ; cmp eax,[esp] ; jne shipped   ; the shipped limiter's foreground test
        mov eax,[esp+0x18] ; test eax,eax ; jg +5 ; mov eax,100    ; the cap (app +0x24; 0 = 100, as shipped)
        cvtsi2ss xmm1,eax ; movss xmm0,[FLOAT_1000] ; divss xmm0,xmm1   ; the frame's length f in ms
        cvttss2si eax,xmm0 ; cvtsi2ss xmm2,eax ; addss xmm2,[margin] ; maxss xmm0,xmm2   ; at least whole ms + margin
        mulss xmm0,[esi+0x1C] ; cvtss2si ebx,xmm0               ; P = its length in counter ticks
        cvttss2si edi,[esi+0x1C]                                ; ticks per ms
        push esp ; call [QueryPerformanceCounter]               ; now
        mov ecx,[STATE] ; mov edx,[STATE+4] ; add ecx,ebx ; adc edx,0
        sub ecx,[esp] ; sbb edx,[esp+4] ; jnz store             ; left = last end + P - now: late (or absurd): no wait
        test ecx,ecx ; jz store ; cmp ecx,ebx ; ja store
        mov eax,[esp] ; mov edx,[esp+4] ; add eax,ecx ; adc edx,0 ; mov [STATE],eax ; mov [STATE+4],edx   ; the deadline
        mov eax,ecx ; xor edx,edx ; div edi ; dec eax ; jle spin   ; whole ms left, less one
        push 1 ; push eax ; call [SleepEx]                      ; the bulk (alertable, as the shipped limiter sleeps)
  spin: push esp ; call [QueryPerformanceCounter]
        mov eax,[esp+4] ; cmp eax,[STATE+4] ; jb wait ; ja store
        mov eax,[esp] ; cmp eax,[STATE] ; jae store
  wait: pause ; jmp spin
 store: mov eax,[esp] ; mov [STATE],eax ; mov eax,[esp+4] ; mov [STATE+4],eax   ; this frame's end (the last counter read)
        add esp,8 ; pop edi ; pop ebx ; ret
shipped: add esp,8 ; pop edi ; pop ebx ; jmp MainLoop_LimitFrameRate   ; the background (30) as shipped

    So each foreground frame ends P ticks after the previous one ended, or at once when it is late (the next one is
    then measured from it: no frame is shortened to catch up), and the first frame after the background (STATE stale)
    starts the count. The frame clock right after it (0x006B1BDF) hands the game the frame's whole milliseconds, its
    fraction dropped as shipped: a frame of exactly whole milliseconds measured a few ticks short would hand one less,
    so a length within FRAME_PACE_MARGIN above whole milliseconds is raised to it (100: 10.02 ms; every other choice's
    fraction is larger: 165 6.06, 240 4.17, 144 6.94, 120 8.33, 60 16.67)."""
    va, _room = dgx_piece("framepace")
    p32 = lambda v: struct.pack("<I", v)  # noqa: E731
    state, state_hi, margin = p32(FRAME_PACE_STATE), p32(FRAME_PACE_STATE + 4), p32(va + FRAME_PACE_MARGIN_OFFSET)
    parts = [
        bytes.fromhex("53" "57" "83ec08"),
        b"\xff\x15" + p32(IAT_GET_FOREGROUND_WINDOW), bytes.fromhex("85c0"), (b"\x0f\x84", "shipped"),
        bytes.fromhex("8bcc" "51" "50"), b"\xff\x15" + p32(IAT_GET_WINDOW_THREAD_PROCESS_ID),
        b"\xff\x15" + p32(IAT_GET_CURRENT_PROCESS_ID), bytes.fromhex("3b0424"), (b"\x0f\x85", "shipped"),
        bytes.fromhex("8b442418" "85c0" "7f05" "b864000000"),
        bytes.fromhex("f30f2ac8") + b"\xf3\x0f\x10\x05" + p32(FLOAT_1000) + bytes.fromhex("f30f5ec1"),
        bytes.fromhex("f30f2cc0" "f30f2ad0") + b"\xf3\x0f\x58\x15" + margin + bytes.fromhex("f30f5fc2"),
        bytes.fromhex("f30f59461c" "f30f2dd8" "f30f2c7e1c"),
        b"\x54\xff\x15" + p32(IAT_QUERY_PERFORMANCE_COUNTER),
        b"\x8b\x0d" + state + b"\x8b\x15" + state_hi + bytes.fromhex("03cb" "83d200"),
        bytes.fromhex("2b0c24" "1b542404"), (0x75, "store"),
        bytes.fromhex("85c9"), (0x74, "store"), bytes.fromhex("3bcb"), (0x77, "store"),
        bytes.fromhex("8b0424" "8b542404" "03c1" "83d200") + b"\xa3" + state + b"\x89\x15" + state_hi,
        bytes.fromhex("8bc1" "33d2" "f7f7" "48"), (0x7E, "spin"),
        bytes.fromhex("6a01" "50") + b"\xff\x15" + p32(IAT_SLEEP_EX),
        ("label", "spin"), b"\x54\xff\x15" + p32(IAT_QUERY_PERFORMANCE_COUNTER),
        bytes.fromhex("8b442404") + b"\x3b\x05" + state_hi, (0x72, "wait"), (0x77, "store"),
        bytes.fromhex("8b0424") + b"\x3b\x05" + state, (0x73, "store"),
        ("label", "wait"), bytes.fromhex("f390"), (0xEB, "spin"),
        ("label", "store"), bytes.fromhex("8b0424") + b"\xa3" + state + bytes.fromhex("8b442404") + b"\xa3" + state_hi,
        bytes.fromhex("83c408" "5f" "5b" "c3"),
        ("label", "shipped"), bytes.fromhex("83c408" "5f" "5b"),
    ]
    code = _assemble(parts)
    code += b"\xe9" + rel32(va + len(code) + 5, FRAME_LIMITER)
    if len(code) > FRAME_PACE_MARGIN_OFFSET:
        raise PatchError("framepace: the code runs into its constant")
    return code + bytes(FRAME_PACE_MARGIN_OFFSET - len(code)) + struct.pack("<f", FRAME_PACE_MARGIN)


def frame_pace_site():
    """(VA, original bytes, patched bytes): the frame's call of the limiter calls the piece."""
    va, _room = dgx_piece("framepace")
    return FRAME_PACE_SITE, FRAME_PACE_SITE_ORIG, b"\xe8" + rel32(FRAME_PACE_SITE + 5, va)


# --- PAUSE2: the client's side of the pause. The host and dgserver (PAUSE1) take a player's
# CD 00 <flags> with its flags unchanged as one toggle request; GameClient_SendPauseToggle sends exactly that. Three
# patches, each with its own switch: the Pause key, the ESC menu's action 6 (PAUSE2b's button closes the menu with it)
# and no AFK kick while the game is paused.
PAUSE_GAMECLIENT = 0x019768C0             # the GameClient (+0x14 its state machine, whose +4 is 5 in a match)
PAUSE_SPORE_ONLINE = 0x019768C4           # the GMS client object SendPauseToggle sends through
PAUSE_GET_CURRENT_SIM = 0x008EF090        # GameSimulator_GetCurrent (eax; clobbers ecx, edx)
PAUSE_IS_OBSERVER = 0x0066D010            # GameClient_IsLocalPlayerObserver (al)
PAUSE_SEND_TOGGLE = 0x006B54D0            # GameClient_SendPauseToggle: CD 00 <the request flags>
PAUSE_VK = 0x13                           # VK_PAUSE
PAUSE_AFK_ONKEY = 0x0066C280              # GameClientAFKListener_OnKey (thiscall (vk, mods), ret 8; ecx unused)
PAUSE_KEY_SLOT = 0x011F03E0               # the AFK listener's vtable (0x011F03DC) slot 1, key down
PAUSE_KEY_SLOT_ORIG = PAUSE_AFK_ONKEY.to_bytes(4, "little")
PAUSE_MENU_BOUND = 0x004EC8E5             # OptionsMenu_OnButtonClicked's `cmp eax,4` (dec'd action) immediate
PAUSE_MENU_BOUND_ORIG, PAUSE_MENU_BOUND_NEW = b"\x04", b"\x05"
PAUSE_MENU_ENTRY = 0x004EC9AC             # the jump table's (0x004EC998) sixth entry: int3 padding as shipped
PAUSE_MENU_ENTRY_ORIG = b"\xcc" * 4
PAUSE_MENU_CLOSE = 0x004EC984             # the switch's shared "close the menu" path (the default case's)
PAUSE_AFK_SITE = 0x0066C72A               # GameClient_UpdateClient: the AFK deadline passed, in a match (eax = GameClient)
PAUSE_AFK_SITE_ORIG = bytes.fromhex("8b8828610000")  # mov ecx,[eax+0x6128] (the disconnect stopwatch)
PAUSE_AFK_IDLE = 0x0066C790               # mov eax,[GameClient]: the path when the deadline hasn't passed
PAUSE_AFK_RESUME = 0x0066C730             # the instruction after the site


def pause_request_code(va):
    """The request helper both pause pieces carry (at `va`; 55 bytes): GameClient_SendPauseToggle only in a match
    (GameClient and its state machine set, state 5 kGameStateDungeon, the GMS client object set, a current simulator)
    and never for a spectator (GameClient_IsLocalPlayerObserver, as GameplayControls_HandleInput asks first). Clobbers
    eax, ecx, edx (cdecl):

        mov eax,[GAMECLIENT] ; test eax,eax ; jz done
        mov ecx,[eax+0x14] ; test ecx,ecx ; jz done ; cmp dword [ecx+4],5 ; jne done
        cmp dword [SPORE_ONLINE],0 ; je done
        call GameSimulator_GetCurrent ; test eax,eax ; jz done
        call GameClient_IsLocalPlayerObserver ; test al,al ; jnz done
        call GameClient_SendPauseToggle
  done: ret"""
    c = bytearray(b"\xa1" + struct.pack("<I", PAUSE_GAMECLIENT) + bytes.fromhex("85c0" "742d" "8b4814" "85c9" "7426"
                                                                                  "83790405" "7520" "833d")
                  + struct.pack("<I", PAUSE_SPORE_ONLINE) + bytes.fromhex("00" "7417"))
    c += b"\xe8" + rel32(va + len(c) + 5, PAUSE_GET_CURRENT_SIM) + bytes.fromhex("85c0" "740e")
    c += b"\xe8" + rel32(va + len(c) + 5, PAUSE_IS_OBSERVER) + bytes.fromhex("84c0" "7505")
    c += b"\xe8" + rel32(va + len(c) + 5, PAUSE_SEND_TOGGLE) + b"\xc3"
    return bytes(c)


PAUSE_HELPER_OFFSET = 0x20                # the request helper's offset in both pause pieces


def pause_key_code():
    """The pausekey piece (at dgx_piece("pausekey")'s VA): the AFK listener's key-down slot (vtable entry
    PAUSE_KEY_SLOT) points here instead of at GameClientAFKListener_OnKey. Every key down passes (the listener gets
    every key, paused or not, and never consumes one); VK_PAUSE asks for a pause through the request helper (at
    +PAUSE_HELPER_OFFSET), then every key goes on to the listener as shipped (so the Pause key still counts as input):

        cmp dword [esp+4],VK_PAUSE ; jne out          ; thiscall (vk, modifiers), ecx = the listener
        push ecx ; call helper ; pop ecx
   out: jmp GameClientAFKListener_OnKey"""
    va, _room = dgx_piece("pausekey")
    c = bytearray(bytes.fromhex("837c2404") + bytes([PAUSE_VK]) + bytes.fromhex("7507" "51" "e8") + b"\0\0\0\0" + b"\x59")
    c[9:13] = rel32(va + 13, va + PAUSE_HELPER_OFFSET)
    c += b"\xe9" + rel32(va + len(c) + 5, PAUSE_AFK_ONKEY)
    return bytes(c) + bytes(PAUSE_HELPER_OFFSET - len(c)) + pause_request_code(va + PAUSE_HELPER_OFFSET)


def pause_key_sites():
    """[(VA, original bytes, patched bytes)]: the AFK listener's key-down slot points at the pausekey piece."""
    return [(PAUSE_KEY_SLOT, PAUSE_KEY_SLOT_ORIG, struct.pack("<I", dgx_piece("pausekey")[0]))]


def pause_menu_code():
    """The pausemenu piece (at dgx_piece("pausemenu")'s VA): OptionsMenu_OnButtonClicked's sixth case. The menu's
    action 6 (OptionsMM.Closed(6), PAUSE2b's button) asks for a pause through the request helper (at
    +PAUSE_HELPER_OFFSET) and closes the menu by the switch's shared path, as the surrender case calls its function
    and falls into it (esi = the menu + 4 there, edi pushed; the helper keeps both):

        call helper ; jmp PAUSE_MENU_CLOSE"""
    va, _room = dgx_piece("pausemenu")
    c = b"\xe8" + rel32(va + 5, va + PAUSE_HELPER_OFFSET) + b"\xe9" + rel32(va + 10, PAUSE_MENU_CLOSE)
    return c + bytes(PAUSE_HELPER_OFFSET - len(c)) + pause_request_code(va + PAUSE_HELPER_OFFSET)


def pause_menu_sites():
    """[(VA, original bytes, patched bytes)]: the switch's bound takes action 6 (`cmp eax,4` -> 5 after the dec) and
    the jump table's sixth entry (int3 padding as shipped) points at the pausemenu piece."""
    return [(PAUSE_MENU_BOUND, PAUSE_MENU_BOUND_ORIG, PAUSE_MENU_BOUND_NEW),
            (PAUSE_MENU_ENTRY, PAUSE_MENU_ENTRY_ORIG, struct.pack("<I", dgx_piece("pausemenu")[0]))]


def afk_hold_code():
    """The afkhold piece (at dgx_piece("afkhold")'s VA): GameClient_UpdateClient jumps here once the AFK deadline has
    passed in a match (eax = the GameClient). While the client simulator's pause state (+0x1F, the code the host
    sent last) is non-zero it restarts the AFK stopwatch as any input does (GameClientAFKListener_OnKey: the deadline
    now + mAFKStopwatchMinutes, the disconnect stopwatch stopped) and takes the "deadline not passed" path, so a paused
    player is never warned or kicked; running, it does the replaced instruction and goes on as shipped:

        push eax ; call GameSimulator_GetCurrent ; test eax,eax ; jz run
        cmp byte [eax+0x1F],0 ; je run
        pop eax ; push 0 ; push 0 ; call GameClientAFKListener_OnKey ; jmp PAUSE_AFK_IDLE
   run: pop eax ; mov ecx,[eax+0x6128] ; jmp PAUSE_AFK_RESUME"""
    va, _room = dgx_piece("afkhold")
    c = bytearray(b"\x50\xe8" + rel32(va + 6, PAUSE_GET_CURRENT_SIM) + bytes.fromhex("85c0" "7415" "80781f00" "740f"
                                                                                     "58" "6a00" "6a00"))
    c += b"\xe8" + rel32(va + len(c) + 5, PAUSE_AFK_ONKEY)
    c += b"\xe9" + rel32(va + len(c) + 5, PAUSE_AFK_IDLE)
    c += b"\x58" + PAUSE_AFK_SITE_ORIG
    c += b"\xe9" + rel32(va + len(c) + 5, PAUSE_AFK_RESUME)
    return bytes(c)


def afk_hold_sites():
    """[(VA, original bytes, patched bytes)]: the 6-byte site jumps to the afkhold piece (and a nop)."""
    va, _room = dgx_piece("afkhold")
    return [(PAUSE_AFK_SITE, PAUSE_AFK_SITE_ORIG, b"\xe9" + rel32(PAUSE_AFK_SITE + 5, va) + b"\x90")]


# --- PAUSE2c: the paused line. ClientFeedback_Update (0x00669CF0, every frame of a match) passes the client's pause
# code (the client simulator's +0x1F) to the HUD alert movie's PauseLine class (client_ui/pauseline/PauseLine.as,
# moviepatch's pauseline) whenever it changes.
PAUSE_LINE_SITE = 0x00669D04              # ClientFeedback_Update after GameTimeManager_IsPaused: add esp,4; test al,al; jnz
PAUSE_LINE_SITE_ORIG = bytes.fromhex("83c404" "84c0" "750a")
PAUSE_LINE_RETURN = 0x00669D15            # the function's ret (paused: no channel update)
PAUSE_LINE_RUN = 0x00669D0B               # running: the instances' and the channels' update
PAUSE_LINE_GAMEUI = 0x0148DDB4            # the GameUI (GameUI_GetTextAlerts(0) reads it); +0x1C its TextAlerts
PAUSE_LINE_VALUE_DTOR = 0x004014B0        # GFx::Value's destructor (fastcall ecx = the value: releases a managed one)
PAUSE_LINE_STATE = 0x01C001E0             # .tls slack: u32 the alert movie's object last called, u8 the code passed
PAUSE_LINE_NAME = b"dgPauseLine"          # PauseLine.NAME: the child the movie's root is asked for


def pause_line_code():
    """The pauseline piece (at dgx_piece("pauseline")'s VA): ClientFeedback_Update's 7 bytes after
    GameTimeManager_IsPaused (al = paused) jump here. Every frame it reads the client's pause code (GameSimulator_GetCurrent
    +0x1F); when the code or the HUD alert movie's object (TextAlerts at GameUI +0x1C: a GFx::Value at +0, its loaded
    flag at +0x18) differs from the last call's (PAUSE_LINE_STATE), it records both and asks the movie's root object
    for its child "dgPauseLine" (GFx ObjectInterface::Invoke, vtable +0x18, thiscall (data, result, name, args, n,
    isDisplayObject), as TextAlerts_CallDisplayMessage calls DisplayMessage; getChildByName answers null in a movie
    without PauseLine). When the answer is a display object it calls its Show(code) (a GFx Int), then releases the
    answer (the Value destructor). Then the original test:
        add esp,4 ; push eax ; call body ; pop eax ; test al,al ; jnz PAUSE_LINE_RETURN ; jmp PAUSE_LINE_RUN
  body: push ebx ; push esi ; push edi
        call GameSimulator_GetCurrent ; test eax,eax ; jz done ; movzx ebx,byte [eax+0x1F]
        mov eax,[GameUI] ; test eax,eax ; jz done ; mov esi,[eax+0x1C] ; test esi,esi ; jz done
        cmp byte [esi+0x18],0 ; je done                     ; the movie isn't loaded
        mov eax,[esi+4] ; and eax,0x8F ; cmp eax,10 ; jne done  ; not a display object
        mov edi,[esi+8] ; cmp edi,[STATE] ; jne go ; cmp bl,[STATE+4] ; je done
    go: mov [STATE],edi ; mov [STATE+4],bl
        sub esp,0x30                                       ; result Value at [esp], argument Value at [esp+0x18]
        xor eax,eax ; mov [esp],eax ; mov [esp+4],eax ; mov [esp+0x18],eax
        mov dword [esp+0x1C],6 ; mov dword [esp+0x20],"dgPauseLine"   ; a String
        push 1 ; push 1 ; lea eax,[esp+0x20] ; push eax ; push "getChildByName" ; lea eax,[esp+0x10] ; push eax
        push edi ; mov ecx,[esi] ; mov eax,[ecx] ; call [eax+0x18]
        test al,al ; jz free
        mov eax,[esp+4] ; and eax,0x8F ; cmp eax,10 ; jne free
        mov dword [esp+0x1C],3 ; mov [esp+0x20],ebx          ; an Int: the code
        push 1 ; push 1 ; lea eax,[esp+0x20] ; push eax ; push "Show" ; push 0 ; push dword [esp+0x1C]
        mov ecx,[esp+0x18] ; mov eax,[ecx] ; call [eax+0x18]
  free: mov ecx,esp ; call GFx::Value::~Value ; add esp,0x30
  done: pop edi ; pop esi ; pop ebx ; ret
        "getChildByName\\0" "dgPauseLine\\0" "Show\\0\""""
    va, _room = dgx_piece("pauseline")
    p32 = lambda v: struct.pack("<I", v)  # noqa: E731
    c = bytearray()
    fix = {}  # label -> [positions of rel8 to patch]

    def jcc8(op, label):  # a short jcc, or a near one (0F 8x rel32) to "done"
        if label == "done":
            c.extend(bytes([0x0F, op + 0x10, 0, 0, 0, 0]))
            fix.setdefault(label, []).append(-(len(c) - 4))
        else:
            c.extend(bytes([op, 0]))
            fix.setdefault(label, []).append(len(c) - 1)

    labels = {}
    c += bytes.fromhex("83c404" "50") + b"\xe8\0\0\0\0"
    body_call = len(c) - 4
    c += bytes.fromhex("58" "84c0") + b"\x0f\x85" + rel32(va + len(c) + 3 + 6, PAUSE_LINE_RETURN)
    c += b"\xe9" + rel32(va + len(c) + 5, PAUSE_LINE_RUN)
    c[body_call:body_call + 4] = rel32(va + body_call + 4, va + len(c))
    c += bytes.fromhex("53" "56" "57") + b"\xe8" + rel32(va + len(c) + 3 + 5, PAUSE_GET_CURRENT_SIM)
    c += bytes.fromhex("85c0")
    jcc8(0x74, "done")
    c += bytes.fromhex("0fb6581f") + b"\xa1" + p32(PAUSE_LINE_GAMEUI) + bytes.fromhex("85c0")
    jcc8(0x74, "done")
    c += bytes.fromhex("8b701c" "85f6")
    jcc8(0x74, "done")
    c += bytes.fromhex("807e1800")
    jcc8(0x74, "done")
    c += bytes.fromhex("8b4604" "258f000000" "83f80a")
    jcc8(0x75, "done")
    c += bytes.fromhex("8b7e08") + b"\x3b\x3d" + p32(PAUSE_LINE_STATE)
    jcc8(0x75, "go")
    c += b"\x3a\x1d" + p32(PAUSE_LINE_STATE + 4)
    jcc8(0x74, "done")
    labels["go"] = len(c)
    c += b"\x89\x3d" + p32(PAUSE_LINE_STATE) + b"\x88\x1d" + p32(PAUSE_LINE_STATE + 4)
    c += bytes.fromhex("83ec30" "31c0" "890424" "89442404" "89442418" "c744241c06000000") + b"\xc7\x44\x24\x20"
    name_at = len(c)
    c += b"\0\0\0\0"
    c += bytes.fromhex("6a01" "6a01" "8d442420" "50") + b"\x68"
    getchild_at = len(c)
    c += b"\0\0\0\0" + bytes.fromhex("8d442410" "50" "57" "8b0e" "8b01" "ff5018" "84c0")
    jcc8(0x74, "free")
    c += bytes.fromhex("8b442404" "258f000000" "83f80a")
    jcc8(0x75, "free")
    c += bytes.fromhex("c744241c03000000" "895c2420" "6a01" "6a01" "8d442420" "50") + b"\x68"
    show_at = len(c)
    c += b"\0\0\0\0" + bytes.fromhex("6a00" "ff74241c" "8b4c2418" "8b01" "ff5018")
    labels["free"] = len(c)
    c += bytes.fromhex("8bcc") + b"\xe8" + rel32(va + len(c) + 2 + 5, PAUSE_LINE_VALUE_DTOR) + bytes.fromhex("83c430")
    labels["done"] = len(c)
    c += bytes.fromhex("5f" "5e" "5b" "c3")
    for label, places in fix.items():
        for at in places:
            if at < 0:  # rel32
                c[-at:-at + 4] = struct.pack("<i", labels[label] - (-at + 4))
                continue
            d = labels[label] - (at + 1)
            assert -128 <= d <= 127, (label, d)
            c[at] = d & 0xFF
    for at, text in ((getchild_at, b"getChildByName"), (name_at, PAUSE_LINE_NAME), (show_at, b"Show")):
        c[at:at + 4] = p32(va + len(c))
        c += text + b"\0"
    return bytes(c)


def pause_line_sites():
    """[(VA, original bytes, patched bytes)]: the 7 bytes after GameTimeManager_IsPaused jump to the pauseline piece
    (and two nops)."""
    va, _room = dgx_piece("pauseline")
    return [(PAUSE_LINE_SITE, PAUSE_LINE_SITE_ORIG, b"\xe9" + rel32(PAUSE_LINE_SITE + 5, va) + b"\x90\x90")]


# The PAUSE2 and PAUSE2c patches in their order: (name = the .dgx piece, patch_bytes keyword and describe key, the
# piece's bytes, its sites, what the sites are)
def pause_patches():
    return (("pausekey", pause_key_code(), pause_key_sites(), "the AFK listener's key-down slot"),
            ("pausemenu", pause_menu_code(), pause_menu_sites(), "the ESC menu's action switch"),
            ("afkhold", afk_hold_code(), afk_hold_sites(), "the AFK check in GameClient_UpdateClient"),
            ("pauseline", pause_line_code(), pause_line_sites(), "ClientFeedback_Update's paused test"))


# --- MONITORSEL: the match's window on the monitor the game's window is on
# As shipped every way out of the windowed front end lands on the primary monitor: a Borderless Window is moved to
# (0, 0) (EACanvas' fullscreen setter 0x007657A0, SetWindowPos(HWND_TOP, 0, 0, w, h)) with the size of D3D adapter 0's
# monitor (the render manager's slot +0x2C, 0x00996300 -> 0x00996230: GetAdapterMonitor + GetMonitorInfoA, asked by
# the display-mode chooser 0x0096B080 with the app property 0x038D0A08, absent = adapter 0), exclusive Fullscreen
# resets the device made on adapter 0 (0x01BD00F0's first field; a Reset can't change it), and the way back centres
# the window in the primary's work area (EACanvas 0x00765640, SystemParametersInfoA(SPI_GETWORKAREA)).
MON_SIZE_SITE = 0x00996300                # the render manager's slot +0x2C (thiscall (adapter, &w, &h), ret 0xC)
MON_SIZE_ORIG = bytes.fromhex("8b44240c" "8b4c2408")  # mov eax,[esp+0xc]; mov ecx,[esp+8]: replaced by jmp + nops
MON_SIZE_GETTER = 0x00996230              # cdecl (adapter, &w, &h): the adapter's monitor size, as shipped
MON_PLACE_SITE = 0x007658C8               # EACanvas' fullscreen setter: call [SetWindowPos] (x, y = 0, 0)
MON_PLACE_ORIG = bytes.fromhex("ff1598c71a01")
MON_WORK_SITE = 0x007656CF                # EACanvas' window placement, centred: call [SystemParametersInfoA]
MON_WORK_ORIG = bytes.fromhex("ff15a4c81a01")
MON_FULL_SITE = 0x0096B0D5                # the display-mode chooser: call 0x0096A360 (the Fullscreen option)
MON_FULL_ORIG = bytes.fromhex("e886f2ffff")
MON_FULL_GETTER = 0x0096A360
MON_BORDERLESS_SITE = 0x0096B0ED          # the display-mode chooser: call 0x0096A2E0 (the Borderless Window option)
MON_BORDERLESS_ORIG = bytes.fromhex("e8eef1ffff")
MON_BORDERLESS_GETTER = 0x0096A2E0
MON_STATE = 0x01C000F0                    # .tls slack: RECT, the monitor the last size answer came from
MON_FLAG = 0x01C00100                     # .tls slack: byte, 1 = this mode change's Fullscreen made borderless
MON_WINDOW = 0x01BCBCA8                   # g_RwWindowHandle: the game's window (the D3D device's)
MON_D3D = 0x01BCE0E0                      # g_RwD3D9: IDirect3D9*
MON_ADAPTER = 0x01BD00F0                  # the device's video mode; its first field is the adapter it was made on
IAT_MONITOR_FROM_WINDOW = 0x011AC848
IAT_MONITOR_FROM_POINT = 0x011AC7BC
IAT_GET_MONITOR_INFO = 0x011AC7C0
IAT_SET_WINDOW_POS = 0x011AC798
IAT_SYSTEM_PARAMETERS_INFO = 0x011AC8A4
MON_ENTRIES = ("size", "place", "work", "full", "borderless")


def _asm(va, items):
    """A two-pass assembler for hand-written pieces: items are bytes, a label (str), (cc, label) for a rel8 jump
    (cc: "jz", "jnz", "jl", "jge", "jle", "jg", "jbe", "ja", "jmp"), a rel32 one ("jz32", "jnz32", "jl32", "jae32", "jge32", "ja32") or
    ("call", va) / ("jmp32", va) for a rel32 one to an address ("jmp32" also to a label).
    Returns (bytes, {label: va})."""
    short = {"jz": 0x74, "jnz": 0x75, "jl": 0x7C, "jge": 0x7D, "jle": 0x7E, "jg": 0x7F, "jbe": 0x76, "jmp": 0xEB,
             "ja": 0x77}
    near = {"jz32": 0x84, "jnz32": 0x85, "jl32": 0x8C, "jae32": 0x83, "jge32": 0x8D, "ja32": 0x87}
    labels = {}
    for final in (False, True):
        out = bytearray()
        for it in items:
            if isinstance(it, str):
                labels[it] = va + len(out)
            elif isinstance(it, (bytes, bytearray)):
                out += it
            elif it[0] in short:
                rel = labels.get(it[1], va + len(out) + 2) - (va + len(out) + 2) if final else 0
                if final and not -128 <= rel <= 127:
                    raise PatchError(f"_asm: {it} is out of a short jump's range")
                out += bytes([short[it[0]], rel & 0xFF])
            elif it[0] in near:
                out += bytes([0x0F, near[it[0]]]) + rel32(va + len(out) + 6, labels.get(it[1], va + len(out) + 6))
            else:
                out += (b"\xe8" if it[0] == "call" else b"\xe9") + rel32(
                    va + len(out) + 5, labels.get(it[1], va + len(out) + 5) if isinstance(it[1], str) else it[1])
    return bytes(out), labels


def _u32(v):
    return struct.pack("<I", v)


def monitor_code():
    """The monitor piece of .dgx: five entries (MON_ENTRIES, monitor_entries() has their VAs). Each falls back to the
    shipped call when anything fails. As assembled here:

      size:  (the render manager's slot +0x2C, jumped to from its first bytes; thiscall (adapter, &w, &h), ret 0xC)
             mov eax,[MON_WINDOW] ; test ; jz orig
             push 1 (MONITOR_DEFAULTTOPRIMARY) ; push eax ; call [MonitorFromWindow] ; test ; jz orig
             sub esp,0x28 ; mov [esp],0x28 (MONITORINFO.cbSize) ; push esp ; push eax ; call [GetMonitorInfoA]
             test ; jz fail
             MON_STATE = rcMonitor ; *w = right - left ; *h = bottom - top ; add esp,0x28 ; ret 0xC
       fail: add esp,0x28
       orig: the shipped body: push the three arguments ; call 0x00996230 ; add esp,0xC ; ret 0xC
      place: (EACanvas' fullscreen setter's call [SetWindowPos]; stdcall, 7 arguments)
             cmp [esp+8],0 (hWndInsertAfter: HWND_TOP = Borderless; HWND_TOPMOST = exclusive) ; jnz go
             MON_STATE's width and height = cx, cy ? else go
             push 0 (MONITOR_DEFAULTTONULL) ; push top ; push left ; call [MonitorFromPoint] ; test ; jz go
             X = MON_STATE.left ; Y = MON_STATE.top
         go: jmp [SetWindowPos]
      work:  (EACanvas' centred placement's call [SystemParametersInfoA]; esi = the canvas, edi/ebx = the window's
             width and height)
             cmp [esp+4],0x30 (SPI_GETWORKAREA) ; jnz orig ; mov eax,[esi+0x8C] (its window) ; test ; jz orig
             MonitorFromWindow(eax, MONITOR_DEFAULTTOPRIMARY) ; GetMonitorInfoA as above
             rcWork's width < edi or height < ebx: fail (the shipped primary's work area)
             *pvParam = rcWork ; add esp,0x28 ; mov eax,1 ; ret 0x10
       fail: add esp,0x28
       orig: jmp [SystemParametersInfoA]
      full:  (the display-mode chooser's call of the Fullscreen option)
             mov byte [MON_FLAG],0 ; call 0x0096A360 ; test al,al ; jz done
             push ebx ; ebx = MonitorFromWindow([MON_WINDOW], MONITOR_DEFAULTTOPRIMARY) (no window, no monitor: keep)
             eax = [MON_D3D] ; test ; jz keep
             GetAdapterMonitor(eax, [MON_ADAPTER]) (vtable +0x3C) ; test ; jz keep ; cmp eax,ebx ; jz keep
             mov byte [MON_FLAG],1 ; pop ebx ; xor al,al ; ret     (Fullscreen elsewhere: not exclusive ...)
       keep: pop ebx ; mov al,1 ; ret
       done: ret
      borderless: call 0x0096A2E0 ; or al,[MON_FLAG] ; ret         (... but a Borderless Window there)"""
    va, room = dgx_piece("monitor")
    info = (bytes.fromhex("83ec28" "c7042428000000" "54" "50") + b"\xff\x15" + _u32(IAT_GET_MONITOR_INFO)
            + bytes.fromhex("85c0"))
    from_window = bytes.fromhex("6a01" "50") + b"\xff\x15" + _u32(IAT_MONITOR_FROM_WINDOW) + bytes.fromhex("85c0")
    items = [
        "size", b"\xa1" + _u32(MON_WINDOW), bytes.fromhex("85c0"), ("jz", "size_orig"),
        from_window, ("jz", "size_orig"), info, ("jz", "size_fail"),
        bytes.fromhex("8b442404") + b"\xa3" + _u32(MON_STATE),                # left
        bytes.fromhex("8b4c240c") + b"\x89\x0d" + _u32(MON_STATE + 8),        # right
        bytes.fromhex("2bc8"),                                                 # ecx = width
        bytes.fromhex("8b442408") + b"\xa3" + _u32(MON_STATE + 4),            # top
        bytes.fromhex("8b542410") + b"\x89\x15" + _u32(MON_STATE + 12),       # bottom
        bytes.fromhex("2bd0" "83c428" "8b442408" "8908" "8b44240c" "8910" "c20c00"),
        "size_fail", bytes.fromhex("83c428"),
        "size_orig", bytes.fromhex("8b44240c" "8b4c2408" "8b542404" "50" "51" "52"), ("call", MON_SIZE_GETTER),
        bytes.fromhex("83c40c" "c20c00"),
        "place", bytes.fromhex("837c240800"), ("jnz", "place_go"),
        b"\xa1" + _u32(MON_STATE + 8) + b"\x2b\x05" + _u32(MON_STATE) + bytes.fromhex("3b442414"), ("jnz", "place_go"),
        b"\xa1" + _u32(MON_STATE + 12) + b"\x2b\x05" + _u32(MON_STATE + 4) + bytes.fromhex("3b442418"),
        ("jnz", "place_go"),
        bytes.fromhex("6a00") + b"\xff\x35" + _u32(MON_STATE + 4) + b"\xff\x35" + _u32(MON_STATE)
        + b"\xff\x15" + _u32(IAT_MONITOR_FROM_POINT) + bytes.fromhex("85c0"), ("jz", "place_go"),
        b"\xa1" + _u32(MON_STATE) + bytes.fromhex("8944240c") + b"\xa1" + _u32(MON_STATE + 4) + bytes.fromhex("89442410"),
        "place_go", b"\xff\x25" + _u32(IAT_SET_WINDOW_POS),
        "work", bytes.fromhex("837c240430"), ("jnz", "work_orig"),
        bytes.fromhex("8b868c000000" "85c0"), ("jz", "work_orig"),
        from_window, ("jz", "work_orig"), info, ("jz", "work_fail"),
        bytes.fromhex("8b44241c" "2b442414" "3bc7"), ("jl", "work_fail"),
        bytes.fromhex("8b442420" "2b442418" "3bc3"), ("jl", "work_fail"),
        bytes.fromhex("8b542434" "8b442414" "8902" "8b442418" "894204" "8b44241c" "894208" "8b442420" "89420c"
                      "83c428" "b801000000" "c21000"),
        "work_fail", bytes.fromhex("83c428"),
        "work_orig", b"\xff\x25" + _u32(IAT_SYSTEM_PARAMETERS_INFO),
        "full", b"\xc6\x05" + _u32(MON_FLAG) + b"\x00", ("call", MON_FULL_GETTER), bytes.fromhex("84c0"),
        ("jz", "full_done"),
        bytes.fromhex("53") + b"\x8b\x1d" + _u32(MON_WINDOW) + bytes.fromhex("85db"), ("jz", "full_keep"),
        bytes.fromhex("6a01" "53") + b"\xff\x15" + _u32(IAT_MONITOR_FROM_WINDOW) + bytes.fromhex("8bd8" "85db"),
        ("jz", "full_keep"),
        b"\xa1" + _u32(MON_D3D) + bytes.fromhex("85c0"), ("jz", "full_keep"),
        b"\xff\x35" + _u32(MON_ADAPTER) + bytes.fromhex("50" "8b00" "ff503c" "85c0"), ("jz", "full_keep"),
        bytes.fromhex("3bc3"), ("jz", "full_keep"),
        b"\xc6\x05" + _u32(MON_FLAG) + bytes.fromhex("01" "5b" "32c0" "c3"),
        "full_keep", bytes.fromhex("5b" "b001" "c3"),
        "full_done", bytes.fromhex("c3"),
        "borderless", ("call", MON_BORDERLESS_GETTER), b"\x0a\x05" + _u32(MON_FLAG) + b"\xc3",
    ]
    code, labels = _asm(va, items)
    if len(code) > room:
        raise PatchError(f"monitor: {len(code)} bytes don't fit the piece's {room}")
    return code, {name: labels[name] for name in MON_ENTRIES}


def monitor_sites():
    """(VA, original bytes, patched bytes) of the five sites, in MON_ENTRIES' order."""
    _code, entry = monitor_code()
    return ((MON_SIZE_SITE, MON_SIZE_ORIG, b"\xe9" + rel32(MON_SIZE_SITE + 5, entry["size"]) + b"\x90\x90\x90"),
            (MON_PLACE_SITE, MON_PLACE_ORIG, b"\xe8" + rel32(MON_PLACE_SITE + 5, entry["place"]) + b"\x90"),
            (MON_WORK_SITE, MON_WORK_ORIG, b"\xe8" + rel32(MON_WORK_SITE + 5, entry["work"]) + b"\x90"),
            (MON_FULL_SITE, MON_FULL_ORIG, b"\xe8" + rel32(MON_FULL_SITE + 5, entry["full"])),
            (MON_BORDERLESS_SITE, MON_BORDERLESS_ORIG, b"\xe8" + rel32(MON_BORDERLESS_SITE + 5, entry["borderless"])))


# --- FRONTFIT: the front end's window fits the primary monitor's work area
# The display-mode chooser 0x0096B080 (cdecl (bool *fullscreen, bool *borderless, int *w, int *h, int *adapter)) sizes
# the windowed front end ([0x0144BC2C] set) from the prefs' WindowSizeWidth/Height when both are stored, else from the
# render manager's monitor size: w = monitor width * 3/4, h = w * 9/16 (written back to the prefs). The height of the
# monitor is never looked at, so on a wide monitor the window is taller than the screen. Both paths end at 0x0096B32F
# (the match's path joins later, at 0x0096B356): esi = the w out-pointer, eax = w ([esp+0x10]), ecx = h ([esp+0x14]),
# then *w = eax, *h = ecx and the config manager's slot +0x2C (0x0095C620: at least 1024 x 576 for the front end). The
# canvas (EACanvas 0x00765640 -> 0x00764170) centres the client rectangle in the work area and grows it by
# AdjustWindowRectEx(style [canvas+0x9C], GetMenu, exstyle [canvas+0xA0]); the front end's style is the start's flags
# 0x1B (0x0096AE71: WS_CAPTION | WS_SYSMENU | WS_THICKFRAME | WS_MINIMIZEBOX, WS_EX_WINDOWEDGE | WS_EX_CLIENTEDGE: 1460 x
# 853 for 1440 x 810 on this PC) or, after some mode changes, none at all (1440 x 810).
FIT_SITE = 0x0096B32F
FIT_ORIG = bytes.fromhex("8b742448" "8b442410" "8b4c2414")  # mov esi,[esp+0x48]; mov eax,[esp+0x10]; mov ecx,[esp+0x14]
FIT_STYLE = 0x00CE0000          # WS_CAPTION | WS_SYSMENU | WS_THICKFRAME | WS_MINIMIZEBOX (flags 0x1B; 0x00766B60)
FIT_EXSTYLE = 0x00000300        # WS_EX_WINDOWEDGE | WS_EX_CLIENTEDGE (flag 0x01)
IAT_ADJUST_WINDOW_RECT_EX = 0x011AC83C
SPI_GETWORKAREA = 0x30


def front_fit_size(w, h, frame, work):
    """What the frontfit piece answers, in Python (the tests' model): frame = AdjustWindowRectEx's (left, top, right,
    bottom) of an empty rectangle, work = the work area's (left, top, right, bottom). The window is centred, so the
    larger of the frame's two sides counts on both: it fits when w <= work width - 2 * max(-left, right) and h <= work
    height - 2 * max(-top, bottom) (signed, as the piece compares). A size that fits is kept; else (16k, 9k) for the
    largest k that fits both ways; when nothing fits (k = 0, a work area no bigger than the frame) the size is kept."""
    fx = 2 * max(-frame[0], frame[2])
    fy = 2 * max(-frame[1], frame[3])
    aw = work[2] - work[0] - fx
    ah = work[3] - work[1] - fy
    if w <= aw and h <= ah:
        return w, h
    if aw <= 0 or ah <= 0:
        return w, h
    k = min(aw >> 4, ah // 9)
    return (16 * k, 9 * k) if k else (w, h)


def front_fit_code():
    """The frontfit piece of .dgx, called from the chooser's common exit (FIT_SITE) in place of its first three
    loads; it returns them (esi = [esp+0x48], eax = w, ecx = h), fitted, with every other register and the stack as
    they were (the code after the site sets the flags itself before reading them). As assembled here:

             pushad ; sub esp,0x20                      (RECT frame at [esp], RECT work at [esp+0x10])
             esi = w ([esp+0x54], the caller's [esp+0x10]) ; edi = h ([esp+0x58])
             frame = 0, 0, 0, 0
             AdjustWindowRectEx(&frame, FIT_STYLE, FALSE, FIT_EXSTYLE) ; test ; jz done
             SystemParametersInfoA(SPI_GETWORKAREA, 0, &work, 0) ; test ; jz done
             ecx = work width - 2 * max(-frame.left, frame.right)
             edx = work height - 2 * max(-frame.top, frame.bottom)
             cmp esi,ecx ; jg fit ; cmp edi,edx ; jle done (signed: it fits)
        fit: test ecx,ecx ; jle done ; test edx,edx ; jle done
             ecx >>= 4 ; eax = edx / 9 (div, ebx = 9) ; eax = min(eax, ecx) ; test ; jz done
             edi = 9 * eax ; esi = 16 * eax
       done: the pushad frame's eax = esi (w), ecx = edi (h), esi = the caller's [esp+0x48] ([esp+0x8C])
             add esp,0x20 ; popad ; ret"""
    va, room = dgx_piece("frontfit")
    items = [
        bytes.fromhex("60" "83ec20" "8b742454" "8b7c2458"
                      "33c0" "890424" "89442404" "89442408" "8944240c"),
        b"\x68" + _u32(FIT_EXSTYLE) + b"\x50" + b"\x68" + _u32(FIT_STYLE) + bytes.fromhex("8d44240c" "50"),
        b"\xff\x15" + _u32(IAT_ADJUST_WINDOW_RECT_EX) + bytes.fromhex("85c0"), ("jz", "done"),
        bytes.fromhex("6a00" "8d442414" "50" "6a00" "6a30"),
        b"\xff\x15" + _u32(IAT_SYSTEM_PARAMETERS_INFO) + bytes.fromhex("85c0"), ("jz", "done"),
        bytes.fromhex("8b0424" "f7d8" "8b4c2408" "3bc1"), ("jge", "x2"), bytes.fromhex("8bc1"),
        "x2", bytes.fromhex("03c0" "8b4c2418" "2b4c2410" "2bc8"),
        bytes.fromhex("8b442404" "f7d8" "8b54240c" "3bc2"), ("jge", "y2"), bytes.fromhex("8bc2"),
        "y2", bytes.fromhex("03c0" "8b54241c" "2b542414" "2bd0"),
        bytes.fromhex("3bf1"), ("jg", "fit"), bytes.fromhex("3bfa"), ("jle", "done"),
        "fit", bytes.fromhex("85c9"), ("jle", "done"), bytes.fromhex("85d2"), ("jle", "done"),
        bytes.fromhex("c1e904" "8bc2" "33d2" "bb09000000" "f7f3" "3bc1"), ("jbe", "k"), bytes.fromhex("8bc1"),
        "k", bytes.fromhex("85c0"), ("jz", "done"),
        bytes.fromhex("8d3cc0" "c1e004" "8bf0"),
        "done", bytes.fromhex("8974243c" "897c2438" "8b84248c000000" "89442424" "83c420" "61" "c3"),
    ]
    code, _labels = _asm(va, items)
    if len(code) > room:
        raise PatchError(f"frontfit: {len(code)} bytes don't fit the piece's {room}")
    return code


def front_fit_site():
    """(VA, original bytes, patched bytes) of the chooser's common exit: call the piece, seven nops."""
    return FIT_SITE, FIT_ORIG, b"\xe8" + rel32(FIT_SITE + 5, dgx_piece("frontfit")[0]) + b"\x90" * 7


# --- MOD5a: rankgate, ability ranks open at the levels a map's LevelUpTuning asks for (MOD0's bytes, proven live)
# LabsPlayer_GetMaxAbilityRank (0x009136A0) is the only reader of the tuning's abilityRankFrequency (+0x10) and
# ultimateRankFrequency (+0x14); every classic tuning holds 2 and 5, high halves 0. Each piece reads a high half; with
# 0 there the caps are exactly the shipped ones.
RANK_GATE_Q_SITE = 0x0091378F             # xor edx,edx; lea eax,[ebx+1]; div dword [ecx+0x10]
RANK_GATE_Q_ORIG = bytes.fromhex("33d2" "8d4301" "f77110")
RANK_GATE_Q_BACK = 0x00913797             # mov [esp+0xc],eax: the shipped path on
RANK_GATE_R_SITE = 0x00913723             # xor edx,edx; lea eax,[ebx-1]; div dword [ecx+0x14]
RANK_GATE_R_ORIG = bytes.fromhex("33d2" "8d43ff" "f77114")
RANK_GATE_R_BACK_CLASSIC = 0x0091372B     # add eax,edi: the shipped path on (kR = 0)
RANK_GATE_R_BACK_DONE = 0x009137A9        # pop edi; mov eax,esi; ...; ret (kR > 0)


def rank_gate_q_code():
    """The rankgate_qwe piece (21 bytes): min(maxAbilityRank, (level + 1 + hi) / lo), lo/hi = abilityRankFrequency's
    low/high 16 bits (ebx = the player's level, ecx = the tuning's data; the min is the shipped code's):
        0F B7 41 12    movzx eax, word [ecx+0x12]   ; hi
        8D 44 03 01    lea eax, [ebx+eax+1]         ; level + 1 + hi
        0F B7 49 10    movzx ecx, word [ecx+0x10]   ; lo
        31 D2          xor edx, edx
        F7 F1          div ecx
        E9 <rel32>     jmp 0x00913797"""
    va = dgx_piece("rankgate_qwe")[0]
    code = bytes.fromhex("0fb74112" "8d440301" "0fb74910" "31d2" "f7f1")
    return code + b"\xe9" + rel32(va + len(code) + 5, RANK_GATE_Q_BACK)


def rank_gate_r_code():
    """The rankgate_r piece (46 bytes); kR = ultimateRankFrequency's high 16 bits, s = edi (1 with startWithAbility4),
    esi = maxUltimateRank + s:
        0F B7 41 16    movzx eax, word [ecx+0x16]   ; kR
        85 C0          test eax, eax
        75 0D          jne .mod
        33 D2 8D 43 FF F7 71 14                     ; kR = 0: the three shipped instructions
        E9 <rel32>     jmp 0x0091372B               ; the shipped path (the min, the level count - 2 case)
      .mod:
        8D 44 03 FF    lea eax, [ebx+eax-1]         ; level - 1 + kR
        0F B7 49 14    movzx ecx, word [ecx+0x14]   ; lo
        33 D2          xor edx, edx
        F7 F1          div ecx
        03 C7          add eax, edi                 ; + s
        3B F0          cmp esi, eax
        72 02          jb .keep
        8B F0          mov esi, eax                 ; esi = min(maxUltimateRank + s, (level - 1 + kR) / lo + s)
      .keep:
        E9 <rel32>     jmp 0x009137A9               ; return esi (no level count - 2 case)"""
    va = dgx_piece("rankgate_r")[0]
    code = bytes.fromhex("0fb74116" "85c0" "750d") + RANK_GATE_R_ORIG
    code += b"\xe9" + rel32(va + len(code) + 5, RANK_GATE_R_BACK_CLASSIC)
    code += bytes.fromhex("8d4403ff" "0fb74914" "33d2" "f7f1" "03c7" "3bf0" "7202" "8bf0")
    return code + b"\xe9" + rel32(va + len(code) + 5, RANK_GATE_R_BACK_DONE)


def rank_gate_patches():
    """The two pieces as (name, code, ((site, original, patched),), what): each site a jmp to its piece, three nops."""
    def site(va, orig, piece):
        return ((va, orig, b"\xe9" + rel32(va + 5, dgx_piece(piece)[0]) + b"\x90" * 3),)
    return (("rankgate_qwe", rank_gate_q_code(), site(RANK_GATE_Q_SITE, RANK_GATE_Q_ORIG, "rankgate_qwe"),
             "Q/W/E's rank cap in LabsPlayer_GetMaxAbilityRank"),
            ("rankgate_r", rank_gate_r_code(), site(RANK_GATE_R_SITE, RANK_GATE_R_ORIG, "rankgate_r"),
             "R's rank cap in LabsPlayer_GetMaxAbilityRank"))


# --- MOD7: rankpips, the ability bar's pips show the rank minus the tuning's ranks beyond the bar's pips
# FUN_00408130 (the ability panel's update, vtable entry 0x011BA814) calls FUN_00407EB0 for slots 3-6 only with the
# local player and its abilities there; at 0x004080AD that function pushes the slot's rank for the pip helper
# FUN_00402E60 (visible = i < rank on its five clips) and loads the helper. MOD7PIPS: the piece saves and restores
# every register and the flags, so at 0x004080B4 only the value pushed differs from the shipped path's (the evidence:
# the mods notes' *The mod in the client's UI (MOD7)*).
RANK_PIPS_SITE = 0x004080AD               # mov ecx,[esp+0x40]; push ecx; mov ecx,[eax]
RANK_PIPS_ORIG = bytes.fromhex("8b4c2440" "51" "8b08")
RANK_PIPS_BACK = 0x004080B4               # call 0x00402E60
RANK_PIPS_TUNE = 0x009106D0               # LabsLevel_GetActiveLevelUpTuning (cdecl, no arguments; may return null)


def rank_pips_code():
    """The rankpips piece (45 bytes), the head:
        push eax                    ; the place of the value to push (the shipped push ecx's)
        pushfd ; pushad             ; every register and the flags, restored by the tail
        call 0x009106D0             ; eax = the active LevelUpTuning's handle (the level's, else Tuning.LevelUpTuning's)
        xor ecx,ecx                 ; offset 0
        test eax,eax ; jz .tail     ; no handle: 0
        mov eax,[eax+0x68]          ; its data
        test eax,eax ; jz .tail     ; no data: 0
        mov ecx,[eax+8] ; sub ecx,5 ; Q/W/E: maxAbilityRank - the bar's five pips
        cmp dword [esp+4],6 ; jne .tail ; pushad's esi: the slot (FUN_00407EB0's third argument)
        mov ecx,[eax+0xc] ; sub ecx,3   ; R (slot 6): maxUltimateRank - its three
      .tail: jmp rankpips_tail"""
    va = dgx_piece("rankpips")[0]
    code = b"\x50\x9c\x60\xe8" + rel32(va + 8, RANK_PIPS_TUNE)
    code += bytes.fromhex("31c9" "85c0" "741a" "8b4068" "85c0" "7413" "8b4808" "83e905" "837c240406" "7506" "8b480c"
                          "83e903")
    return code + b"\xe9" + rel32(va + len(code) + 5, dgx_piece("rankpips_tail")[0])


def rank_pips_tail_code():
    """The rankpips_tail piece (29 bytes):
        test ecx,ecx ; jg .rank ; xor ecx,ecx     ; offset never below 0 (signed)
      .rank: mov eax,[esp+0x68]                   ; the rank (the site's [esp+0x40]; the head went 40 bytes deeper)
        sub eax,ecx ; jae .keep ; xor eax,eax     ; the rank shown, never below 0 (unsigned)
      .keep: mov [esp+0x24],eax                   ; into the place push eax made
        popad ; popfd                             ; every register and the flags as at the site
        mov ecx,[eax]                             ; as shipped: the helper in ecx
        jmp 0x004080B4"""
    va = dgx_piece("rankpips_tail")[0]
    code = bytes.fromhex("85c9" "7f02" "31c9" "8b442468" "2bc1" "7302" "31c0" "89442424" "61" "9d" "8b08")
    return code + b"\xe9" + rel32(va + len(code) + 5, RANK_PIPS_BACK)


def rank_pips_patches():
    """The two parts as (name, code, sites, what): the head with its site (a jmp to it, two nops), the tail without."""
    site = (RANK_PIPS_SITE, RANK_PIPS_ORIG, b"\xe9" + rel32(RANK_PIPS_SITE + 5, dgx_piece("rankpips")[0]) + b"\x90" * 2)
    return (("rankpips", rank_pips_code(), (site,), "the ability bar's rank pips (FUN_00407EB0)"),
            ("rankpips_tail", rank_pips_tail_code(), (), "the ability bar's rank pips, the piece's tail"))


# --- ITEMSETS4: shopsets, the shop's list of builds takes the player's item sets from client_ui/itemshop/ShopSets.as
# Two of the shop's callbacks the movie never uses point to a bare `ret` in the handler table; with the patch they
# point to pieces in .dgx's second page. The table is registered with the ItemShopUI (0x004CB2EF), so that is the object
# a piece gets: handler(object, ui, args, count), cdecl; an argument is 0x18 bytes (interface, type +4, value +8).
# The growth functions copy strings and vectors deeply, destroy the old elements and free the old block, so
# adding to the game's list is safe.
SHOP_SETS_SITES = ((0x013E1198, "shopsets", "MaxisItemShop.OnResultClicked"),
                   (0x013E1190, "shopname", "MaxisItemShop.OnSearchSubmit"))
SHOP_SETS_ORIG = struct.pack("<I", 0x009A3F00)
SHOP_NAME_AT = 0x78                       # in the shopname piece: the member's name, SHOP_NAME_MEMBER
SHOP_NAME_MEMBER = b"shaper\0"
GAME_GET_LOCAL_PLAYER = 0x0066CD30        # GameClient_GetLocalPlayer(1): the spectated player's while spectating
LABSPLAYER_GET_NOUN = 0x00912160          # (player) -> its Noun asset, 0 without a player
BUILDS_RESIZE = 0x004C9380                # thiscall vector of builds (count), ret 4
HEADINGS_RESIZE = 0x004C8F70              # thiscall vector of categories (count), ret 4
ITEMS_INSERT = 0x004C13E0                 # thiscall vector of pointers (at, count, &value), ret 0xC
WSTRING_APPEND = 0x00401CC0               # thiscall wide string (begin, end), ret 8
ROW_FRAME = 0x004C3CF0                    # thiscall RecItems (item asset), ret 4: the frame on that item, or hidden
FLASHUI_GET = 0x004A9530                  # (0) -> the movie's Flash UI; its vtable +0x80 sets a call's return value


def shop_noun_code():
    """The shopnoun piece: eax = the played shaper's Noun asset, the parent's for a skin, as 0x004C9E60 finds it; 0
    without a player or data. Changes eax, ecx, edx."""
    _h = bytes.fromhex
    return _asm(dgx_piece("shopnoun")[0], [
        _h("833dc068970100"),  # cmp [0x019768C0],0
        ("jz", "none"),
        _h("6a01"),  # push 0x1  ; as 0x004C9E60 asks
        ("call", GAME_GET_LOCAL_PLAYER),
        _h("50"),  # push eax
        ("call", LABSPLAYER_GET_NOUN),
        _h("83c408"),  # add esp,0x8
        _h("85c0"),  # test eax,eax
        ("jz", "ret"),
        _h("8b4868"),  # mov ecx,[eax+0x68]  ; the Noun's data
        _h("85c9"),  # test ecx,ecx
        ("jz", "none"),
        _h("8b8914030000"),  # mov ecx,[ecx+0x314]  ; parentNoun
        _h("85c9"),  # test ecx,ecx
        _h("0f45c1"),  # cmovne eax,ecx
        "ret",
        _h("c3"),  # ret
        "none",
        _h("31c0"),  # xor eax,eax
        _h("c3"),  # ret
    ])[0]


def shop_sets_code():
    """The shopsets piece, MaxisItemShop.OnResultClicked(operation:uint, value:uint). The operations:
      1  a new build after the last one (the value is not read), at most 5 added
      2  a new heading in the last added build (the value is not read), at most 5
      3  the character `value` (0x20 to 0xFFFF) appended to that build's last heading, at most 18
      4  the item with the index `value` in the match's shop list appended to that heading, at most 16 in the build
      5  changes nothing and answers the name of the item with the index `value` in the shop list ("Basic_Life.Item";
         the asset's own string, which lives as long as the match), false past the end
      6  the row's selection frame put where the game puts it for the shop's selected item: its first copy without a
         tick, else its first; hidden when the shown build lacks it or nothing was selected (the value is not read)
    Only builds after the game's own are touched: the vector's count less the Noun's recommendedItems count, and only
    while RecItems was filled from that very array. Answers true when it did it, else false and nothing is changed."""
    _h = bytes.fromhex
    return _asm(dgx_piece("shopsets")[0], [
        _h("55"),  # push ebp
        _h("53"),  # push ebx
        _h("56"),  # push esi
        _h("57"),  # push edi
        _h("83ec18"),  # sub esp,0x18
        _h("31db"),  # xor ebx,ebx
        _h("837c243802"),  # cmp [esp+0x38],0x2  ; exactly two arguments
        ("jnz32", "answer"),
        _h("8b442434"),  # mov eax,[esp+0x34]
        _h("85c0"),  # test eax,eax
        ("jz32", "answer"),
        _h("8b4804"),  # mov ecx,[eax+0x4]
        _h("81e18f000000"),  # and ecx,0x8f
        _h("83f904"),  # cmp ecx,0x4
        ("jnz32", "answer"),
        _h("8b481c"),  # mov ecx,[eax+0x1c]
        _h("81e18f000000"),  # and ecx,0x8f
        _h("83f904"),  # cmp ecx,0x4
        ("jnz32", "answer"),
        _h("8b7808"),  # mov edi,[eax+0x8]  ; edi = the operation
        _h("8b6820"),  # mov ebp,[eax+0x20]  ; ebp = the value
        _h("8b74242c"),  # mov esi,[esp+0x2c]  ; esi = the ItemShopUI
        _h("85f6"),  # test esi,esi
        ("jz32", "answer"),
        _h("83ff05"),  # cmp edi,0x5
        ("jz32", "name"),
        _h("83ff06"),  # cmp edi,0x6
        ("jz32", "frame"),
        ("call", dgx_piece("shopnoun")[0]),
        _h("85c0"),  # test eax,eax
        ("jz32", "answer"),
        _h("8b4068"),  # mov eax,[eax+0x68]
        _h("85c0"),  # test eax,eax
        ("jz32", "answer"),
        _h("8b8820030000"),  # mov ecx,[eax+0x320]
        _h("85c9"),  # test ecx,ecx
        ("jz32", "answer"),
        _h("3b4e20"),  # cmp ecx,[esi+0x20]  ; RecItems+0: the list was filled from this Noun's array (so its count is the game's builds)
        ("jnz32", "answer"),
        _h("8b9024030000"),  # mov edx,[eax+0x324]  ; edx = the game's builds
        _h("81c6fc000000"),  # add esi,0xfc  ; esi = the builds' vector, RecItems+0xDC
        _h("8b4e04"),  # mov ecx,[esi+0x4]
        _h("2b0e"),  # sub ecx,[esi]
        _h("c1f905"),  # sar ecx,0x5
        _h("29d1"),  # sub ecx,edx  ; ecx = the builds added since the refill
        ("jl32", "answer"),
        _h("4f"),  # dec edi
        ("jz32", "build"),
        _h("85c9"),  # test ecx,ecx
        ("jz32", "answer"),
        _h("8b7604"),  # mov esi,[esi+0x4]
        _h("83ee10"),  # sub esi,0x10  ; esi = the last build's vector of headings
        _h("4f"),  # dec edi
        ("jz32", "heading"),
        _h("8b4604"),  # mov eax,[esi+0x4]
        _h("3b06"),  # cmp eax,[esi]
        ("jz32", "answer"),
        _h("83e820"),  # sub eax,0x20  ; eax = its last heading
        _h("4f"),  # dec edi
        ("jz32", "char"),
        _h("4f"),  # dec edi
        ("jnz32", "answer"),
        _h("8b54242c"),  # mov edx,[esp+0x2c]
        _h("8b8ad4160000"),  # mov ecx,[edx+0x16d4]  ; the match's shop list
        _h("8b92d8160000"),  # mov edx,[edx+0x16d8]
        _h("29ca"),  # sub edx,ecx
        _h("c1fa02"),  # sar edx,0x2
        _h("39d5"),  # cmp ebp,edx
        ("jae32", "answer"),
        _h("8b2ca9"),  # mov ebp,[ecx+ebp*4]  ; ebp = the item's asset
        _h("85ed"),  # test ebp,ebp
        ("jz32", "answer"),
        _h("8b0e"),  # mov ecx,[esi]
        _h("31d2"),  # xor edx,edx
        "sum",
        _h("035114"),  # add edx,[ecx+0x14]
        _h("2b5110"),  # sub edx,[ecx+0x10]
        _h("83c120"),  # add ecx,0x20
        _h("3b4e04"),  # cmp ecx,[esi+0x4]
        ("jnz", "sum"),
        _h("83fa40"),  # cmp edx,0x40  ; 16 items (4 bytes each) in the build
        ("jge32", "answer"),
        _h("892c24"),  # mov [esp],ebp
        _h("89e2"),  # mov edx,esp
        _h("8d4810"),  # lea ecx,[eax+0x10]  ; the heading's vector of items
        _h("52"),  # push edx
        _h("6a01"),  # push 0x1
        _h("ff7104"),  # push [ecx+0x4]
        ("call", ITEMS_INSERT),
        ("jmp32", "did"),
        "build",
        _h("83f905"),  # cmp ecx,0x5  ; 5 added builds / 5 headings
        ("jge32", "answer"),
        _h("8d441101"),  # lea eax,[ecx+edx*1+0x1]
        _h("50"),  # push eax
        _h("89f1"),  # mov ecx,esi
        ("call", BUILDS_RESIZE),
        ("jmp32", "did"),
        "heading",
        _h("8b4604"),  # mov eax,[esi+0x4]
        _h("2b06"),  # sub eax,[esi]
        _h("c1f805"),  # sar eax,0x5
        _h("83f805"),  # cmp eax,0x5
        ("jge32", "answer"),
        _h("40"),  # inc eax
        _h("50"),  # push eax
        _h("89f1"),  # mov ecx,esi
        ("call", HEADINGS_RESIZE),
        ("jmp32", "did"),
        "char",
        _h("8d4de0"),  # lea ecx,[ebp-0x20]
        _h("81f9dfff0000"),  # cmp ecx,0xffdf  ; 0x20 to 0xFFFF
        ("ja32", "answer"),
        _h("8b5004"),  # mov edx,[eax+0x4]
        _h("2b10"),  # sub edx,[eax]
        _h("83fa24"),  # cmp edx,0x24  ; 18 characters (2 bytes each)
        ("jge32", "answer"),
        _h("892c24"),  # mov [esp],ebp
        _h("89e1"),  # mov ecx,esp
        _h("8d542402"),  # lea edx,[esp+0x2]
        _h("52"),  # push edx
        _h("51"),  # push ecx
        _h("89c1"),  # mov ecx,eax
        ("call", WSTRING_APPEND),
        ("jmp32", "did"),
        "name",
        _h("8b8ed4160000"),  # mov ecx,[esi+0x16d4]
        _h("8b96d8160000"),  # mov edx,[esi+0x16d8]
        _h("29ca"),  # sub edx,ecx
        _h("c1fa02"),  # sar edx,0x2
        _h("39d5"),  # cmp ebp,edx
        ("jae32", "answer"),
        _h("8b0ca9"),  # mov ecx,[ecx+ebp*4]
        _h("85c9"),  # test ecx,ecx
        ("jz32", "answer"),
        _h("8b09"),  # mov ecx,[ecx]  ; the asset's first member: its name
        _h("85c9"),  # test ecx,ecx
        ("jz32", "answer"),
        _h("89cb"),  # mov ebx,ecx
        _h("c744240406000000"),  # mov [esp+0x4],0x6  ; a string
        ("jmp", "send"),
        "frame",
        _h("ffb6b4160000"),  # push [esi+0x16b4]  ; the item every selection hands to that function, 0 at the start
        _h("8d4e20"),  # lea ecx,[esi+0x20]  ; RecItems
        ("call", ROW_FRAME),
        "did",
        _h("43"),  # inc ebx  ; done: the answer is true
        "answer",
        _h("c744240402000000"),  # mov [esp+0x4],0x2  ; a boolean
        "send",
        _h("83242400"),  # and [esp],0x0
        _h("895c2408"),  # mov [esp+0x8],ebx
        _h("6a00"),  # push 0x0
        ("call", FLASHUI_GET),
        _h("59"),  # pop ecx
        _h("85c0"),  # test eax,eax
        ("jz", "out"),
        _h("89e1"),  # mov ecx,esp
        _h("51"),  # push ecx
        _h("8b10"),  # mov edx,[eax]
        _h("89c1"),  # mov ecx,eax
        _h("ff9280000000"),  # call [edx+0x80]  ; the call's return value, as 0x004C8590 sets it
        "out",
        _h("83c418"),  # add esp,0x18
        _h("5f"),  # pop edi
        _h("5e"),  # pop esi
        _h("5b"),  # pop ebx
        _h("5d"),  # pop ebp
        _h("c3"),  # ret
    ])[0]


def shop_name_code():
    """The shopname piece, MaxisItemShop.OnSearchSubmit(object): writes the played shaper's Noun name (shopnoun) into
    the object's member "shaper"; nothing without a player or an object. The member's name is at SHOP_NAME_AT."""
    va = dgx_piece("shopname")[0]
    _h = bytes.fromhex
    code = _asm(va, [
        _h("56"),  # push esi
        _h("83ec18"),  # sub esp,0x18
        _h("837c242c01"),  # cmp [esp+0x2c],0x1  ; exactly one argument
        ("jnz", "out"),
        _h("8b742428"),  # mov esi,[esp+0x28]
        _h("85f6"),  # test esi,esi
        ("jz", "out"),
        _h("8b4604"),  # mov eax,[esi+0x4]
        _h("25cf000000"),  # and eax,0xcf
        _h("83f848"),  # cmp eax,0x48  ; a managed object (8 | 0x40)
        ("jnz", "out"),
        _h("833e00"),  # cmp [esi],0x0
        ("jz", "out"),
        ("call", dgx_piece("shopnoun")[0]),
        _h("85c0"),  # test eax,eax
        ("jz", "out"),
        _h("8b00"),  # mov eax,[eax]  ; the asset's first member: its name
        _h("85c0"),  # test eax,eax
        ("jz", "out"),
        _h("803800"),  # cmp [eax],0x0
        ("jz", "out"),
        _h("83242400"),  # and [esp],0x0
        _h("c744240406000000"),  # mov [esp+0x4],0x6  ; a string
        _h("89442408"),  # mov [esp+0x8],eax
        _h("89e2"),  # mov edx,esp
        _h("8b0e"),  # mov ecx,[esi]
        _h("6a00"),  # push 0x0
        _h("52"),  # push edx
        b"\x68" + _u32(va + SHOP_NAME_AT),  # push the member's name
        _h("ff7608"),  # push [esi+0x8]
        _h("8b01"),  # mov eax,[ecx]
        _h("ff5014"),  # call [eax+0x14]  ; SetMember(object, name, value, not a display object)
        "out",
        _h("83c418"),  # add esp,0x18
        _h("5e"),  # pop esi
        _h("c3"),  # ret
    ])[0]
    return code.ljust(SHOP_NAME_AT, b"\0") + SHOP_NAME_MEMBER


def shop_sets_patches():
    """The pieces as (name, code), and the handler table's two entries as (VA, original, patched)."""
    return ((("shopnoun", shop_noun_code()), ("shopsets", shop_sets_code()), ("shopname", shop_name_code())),
            tuple((va, SHOP_SETS_ORIG, _u32(dgx_piece(piece)[0])) for va, piece, _name in SHOP_SETS_SITES))


def lan_address(text, what):
    """The IPv4 address of a server on another machine: not loopback, wildcard, multicast or reserved. A public
    address is accepted too (the operator's own risk, docs/hosting.md)."""
    try:
        ip = ipaddress.IPv4Address(text)
    except ValueError:
        raise PatchError(f"{what} must be an IPv4 address, got {text!r}") from None
    if ip.is_loopback:
        raise PatchError(f"{what} {ip} is loopback; that is the local profile")
    if ip.is_unspecified or ip.is_multicast or ip.is_reserved:
        raise PatchError(f"{what} {ip} is not a host address")
    return str(ip)


def resolve_profile(profile, host=None, server_host=None, client_bind=None):
    """Return (redirector host, cave address or None) for a profile and its options."""
    if profile not in PROFILES:
        raise PatchError(f"unknown profile {profile!r} (local or lan)")
    if host and server_host and host != server_host:
        raise PatchError(f"two different server hosts: {host} and --server-host {server_host}")
    server = server_host or host
    if profile == "local":
        server = server or "127.0.0.1"
        try:
            ip = ipaddress.IPv4Address(server)
            loopback = ip.is_loopback
        except ValueError:
            ip, loopback = None, server.lower() == "localhost"
        if not loopback:
            raise PatchError(f"the local profile's sockets are loopback-only, so its server host must be "
                             f"loopback, got {server!r}; use --profile lan --server-host {server}")
        # the sockets bind the server's loopback address (A6: lane b's copy binds 127.0.0.2), or --client-bind
        bind = str(ip) if ip else "127.0.0.1"
        if client_bind:
            try:
                bind_ip = ipaddress.IPv4Address(client_bind)
            except ValueError:
                raise PatchError(f"--client-bind must be an IPv4 address, got {client_bind!r}") from None
            if not bind_ip.is_loopback:
                raise PatchError(f"the local profile binds a loopback address, got --client-bind {client_bind}; "
                                 "use --profile lan")
            bind = str(bind_ip)
        return server, bind
    if not server:
        raise PatchError("the lan profile needs --server-host <the server's IPv4 address>")
    server = lan_address(server, "--server-host")
    return server, (lan_address(client_bind, "--client-bind") if client_bind else None)


def check_data_suffix(suffix):
    """--data-suffix: one ASCII letter or digit (the Documents name has room for one more character)."""
    if suffix is not None and not (len(suffix) == 1 and suffix.isascii() and suffix.isalnum()):
        raise PatchError(f"--data-suffix must be one letter or digit, got {suffix!r}")
    return suffix


def patch_bytes(orig, modulus, profile="local", host=None, server_host=None, client_bind=None, data_suffix=None,
                laa=True, preload=True, maptable=True, rating=True, heaplocks=True, numfmt=True, averages=True,
                fade=True, dgx=True, draggrab=True, profilereload=True, ownership=True, fpscap=True, pausekey=True,
                pausemenu=True, afkhold=True, pauseline=True, skinrow=True, monitor=True, frontfit=True,
                rankgate=True, rankpips=True, allshapers=True, shopsets=True, quietbalance=True):
    """Patch a copy of the untouched exe's bytes; returns (patched bytes, summary text). draggrab, fpscap, pausekey,
    pausemenu, afkhold, pauseline, monitor, frontfit, rankgate, rankpips and shopsets need dgx (without the section they are left
    out: their caves live there)."""
    pause_on = {"pausekey": pausekey, "pausemenu": pausemenu, "afkhold": afkhold, "pauseline": pauseline}
    server, cave_address = resolve_profile(profile, host, server_host, client_bind)
    check_data_suffix(data_suffix)
    dgx_size = DGX_SIZE_SHOPSETS if shopsets else DGX_SIZE  # ITEMSETS4: its pieces are on the second page
    data = bytearray(add_dgx_section(orig, dgx_size) if dgx else orig)  # EXESECT: first, so the patches can address .dgx
    if dgx:
        dgx_place(data, "header", DGX_MAGIC)
    pe = pefile.PE(data=bytes(data), fast_load=True)
    off = lambda va: pe.get_offset_from_rva(va - IMAGE_BASE)  # noqa: E731

    def expect(va, want, what):
        got = bytes(data[off(va):off(va) + len(want)])
        if got != want:
            raise PatchError(f"unexpected bytes for {what} at {va:#010x}: {got.hex()} (wrong build?)")

    # --- CA modulus
    if len(modulus) != 128:
        raise PatchError(f"expected a 128-byte (1024-bit) CA modulus, got {len(modulus)}")
    expect(OTG3_ENTRY + 0x180, b"OTG3 Certificate Authority\0", "OTG3 common name")
    expect(OTG3_KEYINFO, (0x80).to_bytes(4, "little") + OTG3_MODULUS.to_bytes(4, "little") +
           (1).to_bytes(4, "little") + b"\x03", "OTG3 key info (size, pointer, exponent 3)")
    expect(OTG3_MODULUS, OTG3_MODULUS_HEAD, "OTG3 modulus")
    data[off(OTG3_MODULUS):off(OTG3_MODULUS) + 128] = modulus
    expect(OTG3_FLAGS, (1).to_bytes(4, "little"), "OTG3 flags")
    data[off(OTG3_FLAGS):off(OTG3_FLAGS) + 4] = (0).to_bytes(4, "little")

    # --- redirector host
    name = server.encode("ascii")
    if len(name) + 1 > len(REDIRECTOR_ORIG):
        raise PatchError(f"host must be at most {len(REDIRECTOR_ORIG) - 1} characters")
    expect(REDIRECTOR_HOST, REDIRECTOR_ORIG, "redirector host")
    data[off(REDIRECTOR_HOST):off(REDIRECTOR_HOST) + len(REDIRECTOR_ORIG)] = name.ljust(len(REDIRECTOR_ORIG), b"\0")

    # --- no UPnP: force NetConnStartup's "-noupnp" path, and refuse ProtoUPnP discovery
    expect(NOUPNP_STRSTR, NOUPNP_STRSTR_ORIG, "NetConnStartup strstr(params, \"-noupnp\")")
    expect(NOUPNP_JNZ, NOUPNP_JNZ_ORIG, "NetConnStartup jnz around ProtoUpnpCreate")
    data[off(NOUPNP_JNZ):off(NOUPNP_JNZ) + 1] = NOUPNP_JMP
    expect(UPNP_DISC, UPNP_DISC_ORIG, "ProtoUpnpControl 'disc'")
    data[off(UPNP_DISC):off(UPNP_DISC) + len(UPNP_DISC_NEW)] = UPNP_DISC_NEW

    # --- narrowed sockets: bind() goes through a cave that narrows 0.0.0.0 to one address
    text = pe.sections[0]
    if text.Name.rstrip(b"\0") != b".text" or text.Misc_VirtualSize != TEXT_VSIZE:
        raise PatchError(f"unexpected first section {text.Name!r} / VirtualSize {text.Misc_VirtualSize:#x} (wrong build?)")
    for site, orig_op in [(va, CALL_BIND) for va in BIND_CALLS] + [(BIND_THUNK, JMP_BIND)]:
        expect(site, orig_op, "call/jmp [bind]")  # checked in every profile: the right build
    if cave_address is None:
        sockets = "sockets as shipped (wildcard binds; loopback patch left out)"
    else:
        cave = bind_cave_code(cave_address)
        text_end = IMAGE_BASE + text.VirtualAddress + text.SizeOfRawData
        if not (IMAGE_BASE + text.VirtualAddress + TEXT_VSIZE <= LOOPBACK_CAVE
                and LOOPBACK_CAVE + len(cave) <= text_end):
            raise PatchError("the bind cave doesn't fit into .text's slack (wrong build?)")
        expect(LOOPBACK_CAVE, bytes(len(cave)), "unused slack after .text")
        if pe.OPTIONAL_HEADER.DllCharacteristics & 0x40 or not pe.FILE_HEADER.Characteristics & 0x1:
            raise PatchError("exe is relocatable (ASLR or relocations); absolute addresses in the cave would break")
        vsize_at = text.get_file_offset() + 8   # IMAGE_SECTION_HEADER.Misc.VirtualSize
        data[vsize_at:vsize_at + 4] = text.SizeOfRawData.to_bytes(4, "little")
        data[off(LOOPBACK_CAVE):off(LOOPBACK_CAVE) + len(cave)] = cave
        for site, op in [(va, 0xE8) for va in BIND_CALLS] + [(BIND_THUNK, 0xE9)]:
            # nop first, so a call's return address stays site + 6 as in the original
            rel = (LOOPBACK_CAVE - (site + 6)) & 0xFFFFFFFF
            data[off(site):off(site) + 6] = bytes([0x90, op]) + rel.to_bytes(4, "little")
        what = "loopback-only" if cave_address == "127.0.0.1" else f"narrowed to {cave_address}"
        sockets = f"sockets {what} (bind cave at {LOOPBACK_CAVE:#010x}, {len(BIND_CALLS) + 1} sites)"
    # --- A6: RakNet's loopback literal follows a loopback bind address other than 127.0.0.1 (lane b)
    expect(RAKNET_LOOPBACK, RAKNET_LOOPBACK_ORIG, "RakNet IPV4_LOOPBACK / IPV6_LOOPBACK")
    if cave_address and cave_address != "127.0.0.1" and ipaddress.IPv4Address(cave_address).is_loopback:
        lit = cave_address.encode("ascii") + b"\0"
        if len(lit) > RAKNET_LOOPBACK_ROOM:
            raise PatchError(f"{cave_address} doesn't fit RakNet's loopback literal")
        data[off(RAKNET_LOOPBACK):off(RAKNET_LOOPBACK) + RAKNET_LOOPBACK_ROOM] = lit.ljust(RAKNET_LOOPBACK_ROOM, b"\0")
        sockets += f", RakNet loopback {cave_address}"
    # --- A5b: a LAN bind address: RakNet's IPV4_LOOPBACK pointer to a copy of it (its start-up send test, see above)
    expect(RAKNET_LOOPBACK_PTR, RAKNET_LOOPBACK.to_bytes(4, "little"), "RakNet IPV4_LOOPBACK pointer")
    if cave_address and not ipaddress.IPv4Address(cave_address).is_loopback:
        lit = cave_address.encode("ascii") + b"\0"
        if len(lit) > LAN_LOOPBACK_ROOM or not (LOOPBACK_CAVE + len(LOOPBACK_CAVE_CODE) <= LAN_LOOPBACK_STRING):
            raise PatchError(f"{cave_address} doesn't fit the slack after the bind cave")
        expect(LAN_LOOPBACK_STRING, bytes(LAN_LOOPBACK_ROOM), "unused slack after the bind cave")
        data[off(LAN_LOOPBACK_STRING):off(LAN_LOOPBACK_STRING) + LAN_LOOPBACK_ROOM] = lit.ljust(LAN_LOOPBACK_ROOM, b"\0")
        data[off(RAKNET_LOOPBACK_PTR):off(RAKNET_LOOPBACK_PTR) + 4] = LAN_LOOPBACK_STRING.to_bytes(4, "little")
        sockets += f", RakNet's own-socket test to {cave_address}"
    summary = (f"redirector host -> {server}; UPnP off (-noupnp forced, discovery refused); {sockets}")

    # --- A6: per-user folders with a suffix (a second client copy beside the first)
    for va, room, name in DATA_FOLDERS:
        old = wide(name)
        expect(va, old + bytes(room - len(old)), f"data folder name {name!r} and its padding")
    if data_suffix:
        names = []
        for va, room, name in DATA_FOLDERS:
            new = wide(name + data_suffix)
            if len(new) > room:
                raise PatchError(f"{name + data_suffix!r} doesn't fit into {room} bytes")
            data[off(va):off(va) + room] = new.ljust(room, b"\0")
            names.append(name + data_suffix)
        summary += f"; data folders %APPDATA%\\{names[0]}, Documents\\{names[1]}"

    # --- Q3b: LARGE_ADDRESS_AWARE (4 GB of address space on 64-bit Windows)
    char_at = pe.FILE_HEADER.get_file_offset() + 0x12   # IMAGE_FILE_HEADER.Characteristics
    if int.from_bytes(data[char_at:char_at + 2], "little") != CHAR_BUILD:
        raise PatchError(f"unexpected PE characteristics {int.from_bytes(data[char_at:char_at + 2], 'little'):#06x} "
                         "(wrong build?)")
    if laa:
        data[char_at:char_at + 2] = (CHAR_BUILD | CHAR_LAA).to_bytes(2, "little")
        summary += "; LARGE_ADDRESS_AWARE (4 GB of address space)"

    # --- SNDBANK: preload every player index's shaper (0-14), not only the first CountPlayers() indexes
    expect(PRELOAD_COUNT, PRELOAD_COUNT_ORIG, "GameClient_PreloadPlayerCharacters' call to GameSimulator_CountPlayers")
    if preload:
        data[off(PRELOAD_COUNT):off(PRELOAD_COUNT) + len(PRELOAD_COUNT_NEW)] = PRELOAD_COUNT_NEW
        summary += "; every player's shaper preloaded (player indexes 0-14)"

    # --- MAPTABLE: a LevelId the map table lacks is named by the lobby table's line of that id
    for va, want, what in ((MAP_LOOP, MAP_LOOP_ORIG, "the map-name method's one-entry loop"),
                           (MAP_MISS, MAP_MISS_ORIG, "the map-name method's not-found exit"),
                           (MAP_FOUND, MAP_FOUND_ORIG, "the map-name method's found path"),
                           (MAP_RESUME, MAP_RESUME_ORIG, "the map-name method's key check")):
        expect(va, want, what)
    tls = next((s for s in pe.sections if s.Name.rstrip(b"\0") == b".tls"), None)
    if (tls is None or tls.VirtualAddress != TLS_VA - IMAGE_BASE or tls.Misc_VirtualSize != TLS_VSIZE
            or tls.SizeOfRawData != TLS_RAW or not tls.Characteristics & 0x80000000):
        raise PatchError("unexpected .tls section (wrong build?)")
    if maptable:
        if pe.OPTIONAL_HEADER.DllCharacteristics & 0x40 or not pe.FILE_HEADER.Characteristics & 0x1:
            raise PatchError("exe is relocatable (ASLR or relocations); absolute addresses in the cave would break")
        if not (LAN_LOOPBACK_STRING + LAN_LOOPBACK_ROOM <= MAP_CAVE
                and MAP_CAVE + len(MAP_CAVE_CODE) <= IMAGE_BASE + text.VirtualAddress + text.SizeOfRawData):
            raise PatchError("the map-name cave doesn't fit into .text's slack (wrong build?)")
        expect(MAP_CAVE, bytes(len(MAP_CAVE_CODE)), "unused slack after the bind cave")
        expect(MAP_KEY, bytes(MAP_KEY_ROOM), "unused slack after the TLS template")
        for sec, size in ((text, text.SizeOfRawData), (tls, TLS_RAW)):  # map the slack (VirtualSize = SizeOfRawData)
            vsize_at = sec.get_file_offset() + 8
            data[vsize_at:vsize_at + 4] = size.to_bytes(4, "little")
        data[off(MAP_CAVE):off(MAP_CAVE) + len(MAP_CAVE_CODE)] = MAP_CAVE_CODE
        data[off(MAP_KEY):off(MAP_KEY) + MAP_KEY_ROOM] = wide(MAP_KEY_TEXT).ljust(MAP_KEY_ROOM, b"\0")
        data[off(MAP_MISS):off(MAP_MISS) + len(MAP_MISS_NEW)] = MAP_MISS_NEW
        summary += f"; every map named by its LevelId's line in FE_CustomGameLobby (map-name cave at {MAP_CAVE:#010x})"

    # --- RATINGSHOW1: the profile box's rating text from the local user's DMAP[0x00070037]
    for va, want, what in ((RATING_SITE1, RATING_SITE1_ORIG, "the extended-data handler's rating value"),
                           (RATING_SITE2, RATING_SITE2_ORIG + RATING_NEXT2, "the main menu bind's rating value")):
        expect(va, want, what)
    if rating:
        if pe.OPTIONAL_HEADER.DllCharacteristics & 0x40 or not pe.FILE_HEADER.Characteristics & 0x1:
            raise PatchError("exe is relocatable (ASLR or relocations); absolute addresses in the cave would break")
        if not (MAP_CAVE + len(MAP_CAVE_CODE) <= RATING_CAVE
                and RATING_CAVE + len(RATING_CAVE_CODE) <= IMAGE_BASE + text.VirtualAddress + text.SizeOfRawData):
            raise PatchError("the rating cave doesn't fit into .text's slack (wrong build?)")
        if not (MAP_KEY + MAP_KEY_ROOM <= RATING_LABEL_VA and RATING_TEXT + RATING_TEXT_ROOM <= TLS_VA + TLS_RAW
                and 2 * (len(RATING_LABEL) + 10) + 2 <= RATING_TEXT_ROOM):
            raise PatchError("the rating text doesn't fit into .tls's slack")
        expect(RATING_CAVE, bytes(len(RATING_CAVE_CODE)), "unused slack after the map-name cave")
        expect(RATING_LABEL_VA, bytes(RATING_LABEL_ROOM + RATING_TEXT_ROOM), "unused slack after the map key")
        for sec, size in ((text, text.SizeOfRawData), (tls, TLS_RAW)):  # map the slack (VirtualSize = SizeOfRawData)
            vsize_at = sec.get_file_offset() + 8
            data[vsize_at:vsize_at + 4] = size.to_bytes(4, "little")
        data[off(RATING_CAVE):off(RATING_CAVE) + len(RATING_CAVE_CODE)] = RATING_CAVE_CODE
        label = RATING_LABEL.encode("utf-16-le")
        data[off(RATING_LABEL_VA):off(RATING_LABEL_VA) + RATING_LABEL_ROOM] = label.ljust(RATING_LABEL_ROOM, b"\0")
        data[off(RATING_SITE1):off(RATING_SITE1) + len(RATING_SITE1_NEW)] = RATING_SITE1_NEW
        data[off(RATING_SITE2):off(RATING_SITE2) + len(RATING_SITE2_NEW)] = RATING_SITE2_NEW
        summary += f"; the profile box shows the rating the server sends (rating cave at {RATING_CAVE:#010x})"
    # --- UICHAN: every Scaleform heap takes its lock, as the movies' sockets need
    for va in HEAP_LOCKS:
        expect(va, HEAP_LOCKS_ORIG, "a heap constructor's UseLocks")
    if heaplocks:
        for va in HEAP_LOCKS:
            data[off(va):off(va) + len(HEAP_LOCKS_NEW)] = HEAP_LOCKS_NEW
        summary += "; the UI's memory heaps take their locks (a movie's socket reads on a thread)"
    # --- NUMFMT: the UI's numbers print with 15 digits: 8.2, not 8.199999999999999
    expect(NUMFMT_FORMAT, NUMFMT_FORMAT_ORIG, "the number-to-string's format")
    expect(NUMFMT_STEP, NUMFMT_STEP_ORIG, "the number-to-string's step to more digits")
    expect(NUMFMT_1E15, NUMFMT_1E15_VALUE, "the 1e15 constant")
    if numfmt:
        data[off(NUMFMT_FORMAT):off(NUMFMT_FORMAT) + len(NUMFMT_FORMAT_NEW)] = NUMFMT_FORMAT_NEW
        data[off(NUMFMT_STEP):off(NUMFMT_STEP) + len(NUMFMT_STEP_NEW)] = NUMFMT_STEP_NEW
        summary += "; the UI's numbers print with 15 digits (8.2, not 8.199999999999999)"
    # --- AVGPREC: the profile's averages are real divisions at full precision: 8.7, not 8.6
    expect(AVERAGES_BLOCK, AVERAGES_ORIG, "the profile averages' block")
    if averages:
        data[off(AVERAGES_BLOCK):off(AVERAGES_BLOCK) + len(AVERAGES_NEW)] = AVERAGES_NEW
        summary += "; the profile's averages at full precision (8.7, not 8.6)"
    # --- FADE1: an enemy creature is drawn by its team bit and fades in and out at the fog's edge
    for va, want, _new, what in FADE_SITES:
        expect(va, want, what)
    if fade:
        for va, _orig, new, _what in FADE_SITES:
            data[off(va):off(va) + len(new)] = new
        summary += "; enemy creatures fade in and out by their team's sight and the fog (0.25 s)"
    # --- DRAGGRAB1: the middle-mouse drag grabs the ground when the preference OptionDragGrab is on
    for va, want, _new in drag_grab_sites():
        expect(va, want, "the drag scroll's hook site")
    for va, want, _new in drag_options_sites():
        expect(va, want, "the gameplay options table's reader")
    expect(OPT_TABLE, OPT_TABLE_FIRST, "the gameplay options table (OptionFilterProfanity first)")
    if dgx and draggrab:
        if pe.OPTIONAL_HEADER.DllCharacteristics & 0x40 or not pe.FILE_HEADER.Characteristics & 0x1:
            raise PatchError("exe is relocatable (ASLR or relocations); absolute addresses in the cave would break")
        if not (RATING_TEXT + RATING_TEXT_ROOM <= DRAG_STATE and DRAG_STATE + DRAG_STATE_ROOM <= TLS_VA + TLS_RAW
                and DRAG_RAY_END + 12 <= DRAG_STATE + DRAG_STATE_ROOM):
            raise PatchError("the drag grab's state doesn't fit into .tls's slack")
        expect(DRAG_STATE, bytes(DRAG_STATE_ROOM), "unused slack after the rating text")
        vsize_at = tls.get_file_offset() + 8      # map .tls's slack (VirtualSize = SizeOfRawData)
        data[vsize_at:vsize_at + 4] = TLS_RAW.to_bytes(4, "little")
        cave_va = dgx_place(data, "draggrab", drag_grab_code())
        for va, _want, new in drag_grab_sites():
            data[off(va):off(va) + len(new)] = new
        table_va = dgx_place(data, "options2", drag_options_piece(data[off(OPT_TABLE):off(OPT_TABLE) + OPT_TABLE_SIZE]))
        for va, _want, new in drag_options_sites():
            data[off(va):off(va) + len(new)] = new
        summary += (f"; the middle-mouse drag grabs the ground when the preference OptionDragGrab is on "
                    f"(cave at {cave_va:#010x}, the Options menu's {OPT_ENTRIES}-entry gameplay table at {table_va:#010x})")
    # --- FPSCAP, FPSCAP2: the foreground's frames at a fixed length, the Options menu's choice
    site_va, site_orig, site_new = fps_cap_site()
    expect(site_va, site_orig, "the frame's call after the frame clock in MainLoop_RunFrame")
    pace_va, pace_orig, pace_new = frame_pace_site()
    expect(pace_va, pace_orig, "the frame's call of the frame limiter in MainLoop_RunFrame")
    if dgx and fpscap:
        fps_va = dgx_place(data, "fpscap", fps_cap_code())
        data[off(site_va):off(site_va) + len(site_new)] = site_new
        frame_va = dgx_place(data, "framepace", frame_pace_code())
        data[off(pace_va):off(pace_va) + len(pace_new)] = pace_new
        summary += (f"; the frame rate limit follows the Options menu's choice (cave at {fps_va:#010x}) and holds "
                    f"the frames at a fixed length (cave at {frame_va:#010x})")
    # --- PAUSE2: the Pause key, the ESC menu's action 6, no AFK kick while paused
    pause_what = {"pausekey": "the Pause key asks the server for a pause (cave at {:#010x})",
                  "pausemenu": "the ESC menu's action 6 asks for a pause (cave at {:#010x})",
                  "afkhold": "no AFK warning or kick while the game is paused (cave at {:#010x})",
                  "pauseline": "the HUD's paused line follows the pause state (cave at {:#010x})"}
    for name, code, sites, what in pause_patches():
        for va, want, _new in sites:
            expect(va, want, what)
        if dgx and pause_on[name]:
            piece_va = dgx_place(data, name, code)
            for va, _want, new in sites:
                data[off(va):off(va) + len(new)] = new
            summary += "; " + pause_what[name].format(piece_va)
    # --- MONITORSEL: the match's window on the monitor the game's window is on
    for va, want, _new in monitor_sites():
        expect(va, want, "a display-mode site (MONITORSEL)")
    if dgx and monitor:
        if not (DRAG_STATE + DRAG_STATE_ROOM <= MON_STATE and MON_FLAG + 1 <= PAUSE_LINE_STATE):
            raise PatchError("the monitor piece's state doesn't fit into .tls's slack")
        expect(MON_STATE, bytes(MON_FLAG + 1 - MON_STATE), "unused slack after the drag grab's state")
        vsize_at = tls.get_file_offset() + 8      # map .tls's slack (VirtualSize = SizeOfRawData)
        data[vsize_at:vsize_at + 4] = TLS_RAW.to_bytes(4, "little")
        piece_va = dgx_place(data, "monitor", monitor_code()[0])
        for va, _want, new in monitor_sites():
            data[off(va):off(va) + len(new)] = new
        summary += (f"; the match's window on the monitor the game's window is on: Borderless there, Fullscreen "
                    f"borderless there when it isn't the device's monitor, back to windowed there (cave at "
                    f"{piece_va:#010x})")
    # --- FRONTFIT: the front end's window fits the primary monitor's work area
    fit_va, fit_orig, fit_new = front_fit_site()
    expect(fit_va, fit_orig, "the display-mode chooser's exit (FRONTFIT)")
    if dgx and frontfit:
        piece_va = dgx_place(data, "frontfit", front_fit_code())
        data[off(fit_va):off(fit_va) + len(fit_new)] = fit_new
        summary += f"; the front end's window fits the screen's work area, 16:9 (cave at {piece_va:#010x})"
    # --- MOD5a: the rank caps follow a map's LevelUpTuning (rankgate), classic's as shipped
    gates = rank_gate_patches()
    for _name, _code, sites, what in gates:
        for va, want, _new in sites:
            expect(va, want, what)
    if dgx and rankgate:
        vas = []
        for name, code, sites, _what in gates:
            vas.append(dgx_place(data, name, code))
            for va, _want, new in sites:
                data[off(va):off(va) + len(new)] = new
        summary += (f"; ability ranks open at the levels a map's LevelUpTuning asks for, classic's as shipped "
                    f"(caves at {vas[0]:#010x} and {vas[1]:#010x})")
    # --- MOD7: the ability bar's pips, the rank minus the tuning's ranks beyond the bar's pips (classic's: none)
    pips = rank_pips_patches()
    for _name, _code, sites, what in pips:
        for va, want, _new in sites:
            expect(va, want, what)
    if dgx and rankpips:
        vas = []
        for name, code, sites, _what in pips:
            vas.append(dgx_place(data, name, code))
            for va, _want, new in sites:
                data[off(va):off(va) + len(new)] = new
        summary += (f"; the ability bar's pips show a rank beyond the bar's pips as the rank minus the extra ranks, "
                    f"classic's as shipped (caves at {vas[0]:#010x} and {vas[1]:#010x})")
    # --- ITEMSETS4: the shop's list of builds takes the player's item sets from a class of ours
    pieces, sites = shop_sets_patches()
    for va, want, _new in sites:
        expect(va, want, "the shop's unused callbacks")
    if dgx and shopsets:
        for name, code in pieces:
            dgx_place(data, name, code)
        for va, _want, new in sites:
            data[off(va):off(va) + len(new)] = new
        summary += (f"; the shop's list of builds takes added sets (pieces at {dgx_piece('shopsets')[0]:#010x} and "
                    f"{dgx_piece('shopname')[0]:#010x})")
    if dgx:
        summary += f"; an executable section .dgx at {DGX_VA:#010x} ({dgx_size} bytes) for later patches"
    # --- PROFILE2: the Profile loads the same player again when asked (its mode tabs)
    expect(PROFILE_RELOAD_SITE, PROFILE_RELOAD_ORIG, "the Profile's same-player check")
    if profilereload:
        data[off(PROFILE_RELOAD_SITE):off(PROFILE_RELOAD_SITE) + len(PROFILE_RELOAD_NEW)] = PROFILE_RELOAD_NEW
        summary += "; the Profile loads its player again when asked (its mode tabs)"
    # --- ECONC1: skins and wards owned by the inventory again (the Collection's locks and price, shaper select)
    sites = ownership_sites()
    for va, want, _new, what in sites:
        expect(va, want, what)
    if ownership:
        for va, _want, new, _what in sites:
            data[off(va):off(va) + len(new)] = new
        summary += "; skins and wards owned by the inventory (the Collection's locks, shaper select), shapers always"
    # --- COLLBASE: a shaper's default skin in the Collection's row of skins
    expect(SKIN_ROW_SITE, SKIN_ROW_ORIG, "the Collection's default skin")
    if skinrow:
        data[off(SKIN_ROW_SITE):off(SKIN_ROW_SITE) + len(SKIN_ROW_NEW)] = SKIN_ROW_NEW
        summary += "; the Collection's row of skins shows a shaper's default skin too"
    # --- PROFILE4: the Profile's Career keeps every shaper with games
    for va, want, _new in ALL_SHAPERS_SITES:
        expect(va, want, "the Profile's five most played shapers")
    if allshapers:
        for va, _want, new in ALL_SHAPERS_SITES:
            data[off(va):off(va) + len(new)] = new
        summary += "; the Profile's Career keeps every shaper with games, not the five most played"
    # --- NP5: no "Waypoints balance has increased" from the client itself
    expect(QUIET_BALANCE_SITE, QUIET_BALANCE_ORIG, "the client's own Waypoints notification")
    if quietbalance:
        data[off(QUIET_BALANCE_SITE):off(QUIET_BALANCE_SITE) + len(QUIET_BALANCE_NEW)] = QUIET_BALANCE_NEW
        summary += "; no Waypoints notification of the client's own (the server says where they came from)"
    return bytes(data), summary


def describe_option_table(at, dgx):
    """describe()'s optiontable: which gameplay table the Options code reads. "as-shipped" (EA's 12 entries at
    0x011D1988), "on" (.dgx's options2 piece with this script's OPT_ENTRIES entries), "old" (the options piece at
    0x01C84400, as v0.25.2's setup (13 entries) or FPSCAP's (16) left it: the next setup run patches from the untouched
    exe and moves the readers to options2) or "unknown"."""
    sites = drag_options_sites()
    got = tuple(at(va, len(want)) for va, want, _new in sites)
    if got == tuple(want for _va, want, _new in sites):
        return "as-shipped"
    if (dgx == "on" and got == tuple(new for _va, _want, new in sites)
            and at(dgx_piece("options2")[0], OPT_PIECE_SIZE) == drag_options_piece(at(OPT_TABLE, OPT_TABLE_SIZE))):
        return "on"
    if (dgx == "on" and all(at(va, len(accepted[0])) in accepted for va, accepted in drag_options_old_sites())
            and at(OPT_OLD_TABLE, OPT_TABLE_SIZE) == at(OPT_TABLE, OPT_TABLE_SIZE)):
        return "old"
    return "unknown"


def describe(data):
    """What an exe (patched or not) carries, as an ordered dict of strings (--show)."""
    pe = pefile.PE(data=bytes(data), fast_load=True)
    off = lambda va: pe.get_offset_from_rva(va - IMAGE_BASE)  # noqa: E731
    at = lambda va, n: bytes(data[off(va):off(va) + n])  # noqa: E731
    out = {}
    host = at(REDIRECTOR_HOST, len(REDIRECTOR_ORIG))
    out["redirector"] = host.split(b"\0", 1)[0].decode("ascii", "replace")
    cave = at(LOOPBACK_CAVE, len(LOOPBACK_CAVE_CODE))
    if at(BIND_THUNK, 6) == JMP_BIND:
        out["bind"] = "as-shipped"
    elif cave[:-10] == LOOPBACK_CAVE_CODE[:-10] and cave[-6:] == JMP_BIND:
        out["bind"] = str(ipaddress.IPv4Address(cave[-10:-6]))
    else:
        out["bind"] = "unknown"
    for key, (va, room, _name) in zip(("appdata", "documents"), DATA_FOLDERS):
        raw = at(va, room)
        end = next((i for i in range(0, room - 1, 2) if raw[i:i + 2] == b"\0\0"), room)
        out[key] = raw[:end].decode("utf-16-le", "replace")
    # where RakNet's IPV4_LOOPBACK points: the literal (A6 rewrites it for a loopback lane) or, since A5b, the lan
    # profile's copy of its bind address in the cave's slack
    ptr = int.from_bytes(at(RAKNET_LOOPBACK_PTR, 4), "little")
    target, room = ((LAN_LOOPBACK_STRING, LAN_LOOPBACK_ROOM) if ptr == LAN_LOOPBACK_STRING
                    else (RAKNET_LOOPBACK, RAKNET_LOOPBACK_ROOM))
    out["raknet_loopback"] = at(target, room).split(b"\0", 1)[0].decode("ascii", "replace")
    if ptr not in (RAKNET_LOOPBACK, LAN_LOOPBACK_STRING):
        out["raknet_loopback"] = f"unknown pointer {ptr:#010x}"
    out["ca_sha256"] = hashlib.sha256(at(OTG3_MODULUS, 128)).hexdigest()[:16]
    out["ca_flag"] = str(int.from_bytes(at(OTG3_FLAGS, 4), "little"))
    out["laa"] = "on" if pe.FILE_HEADER.Characteristics & CHAR_LAA else "off"
    count = at(PRELOAD_COUNT, len(PRELOAD_COUNT_ORIG))
    out["preload"] = {PRELOAD_COUNT_NEW: "all", PRELOAD_COUNT_ORIG: "as-shipped"}.get(count, "unknown")
    miss = at(MAP_MISS, len(MAP_MISS_ORIG))
    if miss == MAP_MISS_ORIG:
        out["maptable"] = "as-shipped"
    elif (miss[:5] == MAP_MISS_NEW and at(MAP_CAVE, len(MAP_CAVE_CODE)) == MAP_CAVE_CODE
          and at(MAP_KEY, len(wide(MAP_KEY_PREFIX)) - 2) == wide(MAP_KEY_PREFIX)[:-2]):
        out["maptable"] = "on"
    else:
        out["maptable"] = "unknown"
    site1, site2 = at(RATING_SITE1, len(RATING_SITE1_ORIG)), at(RATING_SITE2, len(RATING_SITE2_ORIG))
    if site1 == RATING_SITE1_ORIG and site2 == RATING_SITE2_ORIG:
        out["rating"] = "as-shipped"
    elif (site1 == RATING_SITE1_NEW and site2 == RATING_SITE2_NEW
          and at(RATING_CAVE, len(RATING_CAVE_CODE)) == RATING_CAVE_CODE
          and at(RATING_LABEL_VA, 2 * len(RATING_LABEL)) == RATING_LABEL.encode("utf-16-le")):
        out["rating"] = "on"
    else:
        out["rating"] = "unknown"
    locks = {at(va, len(HEAP_LOCKS_NEW)) for va in HEAP_LOCKS}
    out["heaplocks"] = {frozenset({HEAP_LOCKS_NEW}): "on", frozenset({HEAP_LOCKS_ORIG}): "as-shipped"}.get(frozenset(locks), "unknown")
    numfmt = (at(NUMFMT_FORMAT, len(NUMFMT_FORMAT_NEW)), at(NUMFMT_STEP, len(NUMFMT_STEP_NEW)))
    out["numfmt"] = {(NUMFMT_FORMAT_NEW, NUMFMT_STEP_NEW): "on", (NUMFMT_FORMAT_ORIG, NUMFMT_STEP_ORIG): "as-shipped"}.get(numfmt, "unknown")
    out["averages"] = {AVERAGES_NEW: "on", AVERAGES_ORIG: "as-shipped"}.get(at(AVERAGES_BLOCK, len(AVERAGES_ORIG)), "unknown")
    fade = tuple(at(va, len(o)) for va, o, _n, _w in FADE_SITES)
    out["fade"] = {tuple(n for _v, _o, n, _w in FADE_SITES): "on",
                   tuple(o for _v, o, _n, _w in FADE_SITES): "as-shipped"}.get(fade, "unknown")
    sec = next((s for s in pe.sections if s.Name.rstrip(b"\0") == DGX_NAME), None)
    if sec is None:
        out["dgx"] = "as-shipped"
    elif (sec.VirtualAddress == DGX_VA - IMAGE_BASE and sec.Misc_VirtualSize == sec.SizeOfRawData
          and sec.SizeOfRawData in (DGX_SIZE, DGX_SIZE_SHOPSETS)
          and sec.Characteristics == DGX_CHARACTERISTICS and at(DGX_VA, len(DGX_MAGIC)) == DGX_MAGIC):
        out["dgx"] = "on"
    else:
        out["dgx"] = "unknown"
    # draggrab: the cave and its three sites with a gameplay table of ours, this setup's ("on") or an older setup's
    # ("old"); optiontable tells the two apart, so an exe of an older setup reads draggrab=on optiontable=old (HUDSCALE2)
    table = describe_option_table(at, out["dgx"])
    sites = drag_grab_sites()
    got = tuple(at(va, len(want)) for va, want, _new in sites)
    if got == tuple(want for _va, want, _new in sites) and table == "as-shipped":
        out["draggrab"] = "as-shipped"
    elif (out["dgx"] == "on" and got == tuple(new for _va, _want, new in sites)
          and at(dgx_piece("draggrab")[0], len(drag_grab_code())) == drag_grab_code() and table in ("on", "old")):
        out["draggrab"] = "on"
    else:
        out["draggrab"] = "unknown"
    out["optiontable"] = table
    out["profilereload"] = {PROFILE_RELOAD_NEW: "on", PROFILE_RELOAD_ORIG: "as-shipped"}.get(
        at(PROFILE_RELOAD_SITE, len(PROFILE_RELOAD_ORIG)), "unknown")
    sites = ownership_sites()
    got = tuple(at(va, len(want)) for va, want, _new, _what in sites)
    out["ownership"] = {tuple(new for _va, _want, new, _what in sites): "on",
                        tuple(want for _va, want, _new, _what in sites): "as-shipped"}.get(got, "unknown")
    site_va, site_orig, site_new = fps_cap_site()
    pace_va, pace_orig, pace_new = frame_pace_site()
    site, pace = at(site_va, len(site_orig)), at(pace_va, len(pace_orig))
    if site == site_orig and pace == pace_orig:
        out["fpscap"] = "as-shipped"
    elif (out["dgx"] == "on" and site == site_new and pace == pace_new
          and at(dgx_piece("fpscap")[0], len(fps_cap_code())) == fps_cap_code()
          and at(dgx_piece("framepace")[0], len(frame_pace_code())) == frame_pace_code()):
        out["fpscap"] = "on"
    else:
        out["fpscap"] = "unknown"
    for name, code, sites, _what in pause_patches():  # PAUSE2
        got = tuple(at(va, len(want)) for va, want, _new in sites)
        if got == tuple(want for _va, want, _new in sites):
            out[name] = "as-shipped"
        elif (out["dgx"] == "on" and got == tuple(new for _va, _want, new in sites)
              and at(dgx_piece(name)[0], len(code)) == code):
            out[name] = "on"
        else:
            out[name] = "unknown"
    out["skinrow"] = {SKIN_ROW_NEW: "on", SKIN_ROW_ORIG: "as-shipped"}.get(
        at(SKIN_ROW_SITE, len(SKIN_ROW_ORIG)), "unknown")
    sites, code = monitor_sites(), monitor_code()[0]  # MONITORSEL
    got = tuple(at(va, len(want)) for va, want, _new in sites)
    if got == tuple(want for _va, want, _new in sites):
        out["monitor"] = "as-shipped"
    elif (out["dgx"] == "on" and got == tuple(new for _va, _want, new in sites)
          and at(dgx_piece("monitor")[0], len(code)) == code):
        out["monitor"] = "on"
    else:
        out["monitor"] = "unknown"
    fit_va, fit_orig, fit_new = front_fit_site()  # FRONTFIT
    fit_code = front_fit_code()
    site = at(fit_va, len(fit_orig))
    if site == fit_orig:
        out["frontfit"] = "as-shipped"
    elif out["dgx"] == "on" and site == fit_new and at(dgx_piece("frontfit")[0], len(fit_code)) == fit_code:
        out["frontfit"] = "on"
    else:
        out["frontfit"] = "unknown"
    out["rankgate"] = describe_rank_gate(at, out["dgx"])  # MOD5a
    out["rankpips"] = describe_rank_pips(at, out["dgx"])  # MOD7
    got = tuple(at(va, len(want)) for va, want, _new in ALL_SHAPERS_SITES)  # PROFILE4
    out["allshapers"] = {tuple(new for _va, _want, new in ALL_SHAPERS_SITES): "on",
                         tuple(want for _va, want, _new in ALL_SHAPERS_SITES): "as-shipped"}.get(got, "unknown")
    pieces, sites = shop_sets_patches()  # ITEMSETS4
    got = tuple(at(va, len(want)) for va, want, _new in sites)
    if got == tuple(want for _va, want, _new in sites):
        out["shopsets"] = "as-shipped"
    elif (out["dgx"] == "on" and sec.SizeOfRawData == DGX_SIZE_SHOPSETS and got == tuple(new for _va, _want, new in sites)
          and all(at(dgx_piece(name)[0], len(code)) == code for name, code in pieces)):
        out["shopsets"] = "on"
    else:
        out["shopsets"] = "unknown"
    out["quietbalance"] = {QUIET_BALANCE_NEW: "on", QUIET_BALANCE_ORIG: "as-shipped"}.get(  # NP5
        at(QUIET_BALANCE_SITE, len(QUIET_BALANCE_ORIG)), "unknown")
    return out


def describe_rank_pips(at, dgx):
    """describe()'s rankpips: "on" (the site jumps to the head, both parts hold rank_pips_patches()' bytes),
    "as-shipped" (the site as shipped) or "unknown"."""
    (name, code, sites, _w), (tname, tcode, _s, _tw) = rank_pips_patches()
    va, want, new = sites[0]
    got = at(va, len(want))
    if got == want:
        return "as-shipped"
    if (dgx == "on" and got == new and at(dgx_piece(name)[0], len(code)) == code
            and at(dgx_piece(tname)[0], len(tcode)) == tcode):
        return "on"
    return "unknown"


def describe_rank_gate(at, dgx):
    """describe()'s rankgate: "on" (both sites jump to their pieces, both pieces hold rank_gate_patches()' bytes),
    "as-shipped" (both sites as shipped) or "unknown"."""
    states = []
    for name, code, sites, _what in rank_gate_patches():
        got = tuple(at(va, len(want)) for va, want, _new in sites)
        if got == tuple(want for _va, want, _new in sites):
            states.append("as-shipped")
        elif dgx == "on" and got == tuple(new for _va, _want, new in sites) and at(dgx_piece(name)[0], len(code)) == code:
            states.append("on")
        else:
            states.append("unknown")
    return states[0] if len(set(states)) == 1 and states[0] != "unknown" else "unknown"


def main(argv):
    if len(argv) == 3 and argv[1] == "--show":
        # read only: what the exe carries (A6: run_session.ps1 -Lane checks a lane's copy with it)
        with open(argv[2], "rb") as f:
            for key, value in describe(f.read()).items():
                print(f"{key}={value}")
        return
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("exe", help="the working copy's Dawngate.exe (never client/ia_*)")
    ap.add_argument("modulus", help="ca_modulus.bin from server/tools/make_certs.py")
    ap.add_argument("host", nargs="?", help="redirector host (the A4 form; same as --server-host)")
    ap.add_argument("--profile", choices=PROFILES, default="local")
    ap.add_argument("--server-host", help="the server's IPv4 address (lan: required)")
    ap.add_argument("--client-bind", help="narrow the client's wildcard binds to this address of this machine "
                                          "(lan: a LAN address; local: a loopback address, default the server host)")
    ap.add_argument("--data-suffix", help="A6: one letter or digit appended to the per-user folders "
                                          "(%%APPDATA%%\\DawngateData<X>, Documents\\Dawngate<X>)")
    ap.add_argument("--laa", choices=("on", "off"), default="on",
                    help="Q3b: LARGE_ADDRESS_AWARE (4 GB of address space instead of 2 GB); on by default")
    ap.add_argument("--preload", choices=("on", "off"), default="on",
                    help="SNDBANK: preload every player index's shaper (and its sound banks); on by default")
    ap.add_argument("--maptable", choices=("on", "off"), default="on",
                    help="MAPTABLE: name every map by its LevelId's line in FE_CustomGameLobby; on by default")
    ap.add_argument("--heap-locks", choices=("on", "off"), default="on",
                    help="UICHAN: every Scaleform heap takes its lock, as the movies' sockets need; on by default")
    ap.add_argument("--number-format", choices=("on", "off"), default="on",
                    help="NUMFMT: the UI's numbers print with 15 digits (8.2, not 8.199999999999999); on by default")
    ap.add_argument("--averages", choices=("on", "off"), default="on",
                    help="AVGPREC: the profile's averages are real divisions at full precision (8.7, not 8.6); on by default")
    ap.add_argument("--profile-reload", choices=("on", "off"), default="on",
                    help="PROFILE2: the Profile loads the same player again when asked (its mode tabs); on by default")
    ap.add_argument("--ownership", choices=("on", "off"), default="on",
                    help="ECONC1: shaper skins and wards are owned by the inventory (the Collection's locks, prices and "
                         "buy button; shaper select's skin page and ward carousel), shapers always; on by default")
    ap.add_argument("--fade", choices=("on", "off"), default="on",
                    help="FADE1: enemy creatures are drawn by their team's sight and fade in and out; on by default")
    ap.add_argument("--rating", choices=("on", "off"), default="on",
                    help="RATINGSHOW1: the main menu's profile box shows the rating the server sends; on by default")
    ap.add_argument("--dgx", choices=("on", "off"), default="on",
                    help="EXESECT: append the executable section .dgx (room for later patches); on by default")
    ap.add_argument("--drag-grab", choices=("on", "off"), default=None,
                    help="DRAGGRAB1: the middle-mouse drag grabs the ground when the game's preference OptionDragGrab "
                         "is on (the joystick as shipped while it is off or missing), and the Options menu's 13th to "
                         "19th gameplay entries OptionDragGrab (DRAGGRAB2b), OptionFpsCapBit0..2 (FPSCAP) and "
                         "OptionHudScaleBit0..2 (HUDSCALE2); needs .dgx; on with --dgx on")
    ap.add_argument("--fps-cap", choices=("on", "off"), default=None,
                    help="FPSCAP, FPSCAP2: the foreground's frames are held at a fixed length, the Options menu's "
                         "choice (60, 100, 120, 144, 165, 240; 100 when none is stored); needs .dgx; on with --dgx on")
    ap.add_argument("--pause-key", choices=("on", "off"), default=None,
                    help="PAUSE2: the keyboard's Pause key asks the server to pause or resume a match (players only); "
                         "needs .dgx; on with --dgx on")
    ap.add_argument("--pause-menu", choices=("on", "off"), default=None,
                    help="PAUSE2: the ESC menu's action 6 (its Pause button) asks the server to pause or resume; needs "
                         ".dgx; on with --dgx on")
    ap.add_argument("--afk-hold", choices=("on", "off"), default=None,
                    help="PAUSE2: no AFK warning or kick while the game is paused (the 4 minutes count from the last "
                         "input or the pause's end); needs .dgx; on with --dgx on")
    ap.add_argument("--pause-line", choices=("on", "off"), default=None,
                    help="PAUSE2c: the HUD's paused line (the pause state passed to the alert movie's PauseLine class "
                         "when it changes); needs .dgx; on with --dgx on")
    ap.add_argument("--skin-row", choices=("on", "off"), default="on",
                    help="COLLBASE: the Collection's row of skins shows a shaper's default skin too; on by default")
    ap.add_argument("--all-shapers", choices=("on", "off"), default="on",
                    help="PROFILE4: the Profile's Career keeps every shaper with games, not the five most played (goes "
                         "with our list in zz_CollectionItems.snap: EA's chart has room for five); on by default")
    ap.add_argument("--quiet-balance", choices=("on", "off"), default="on",
                    help="NP5: the client's own notification \"Waypoints balance has increased\" is out (the server's "
                         "say where Waypoints came from); on by default")
    ap.add_argument("--monitor", choices=("on", "off"), default=None,
                    help="MONITORSEL: the match's window goes to the monitor the game's window is on (Borderless Window "
                         "there; Fullscreen too, borderless, when that isn't the device's monitor; back to windowed "
                         "there); needs .dgx; on with --dgx on")
    ap.add_argument("--front-fit", choices=("on", "off"), default=None,
                    help="FRONTFIT: the front end's window fits the primary monitor's work area (the stored or computed "
                         "size, when too big, becomes the largest 16:9 that fits; a size that fits stays); needs .dgx; "
                         "on with --dgx on")
    ap.add_argument("--rank-gate", choices=("on", "off"), default=None,
                    help="MOD5a: ability ranks open at the levels a map's LevelUpTuning asks for (the high halves of "
                         "its two rank frequencies; classic's tuning keeps the shipped caps); needs .dgx; on with "
                         "--dgx on, the match host's copy too")
    ap.add_argument("--rank-pips", choices=("on", "off"), default=None,
                    help="MOD7: the ability bar's rank pips show the rank minus the tuning's ranks beyond the bar's "
                         "five and three pips (classic's tuning: as shipped); needs .dgx; on with --dgx on")
    ap.add_argument("--shop-sets", choices=("on", "off"), default=None,
                    help="ITEMSETS4: the class in the match shop's movie can add the player's item sets to the shop's list "
                         "of recommended items; needs .dgx, which has 0x2000 bytes with it; on with --dgx on")
    args = ap.parse_args(argv[1:])
    for flag, value in (("--drag-grab", args.drag_grab), ("--fps-cap", args.fps_cap), ("--pause-key", args.pause_key),
                        ("--pause-menu", args.pause_menu), ("--afk-hold", args.afk_hold),
                        ("--pause-line", args.pause_line), ("--monitor", args.monitor),
                        ("--front-fit", args.front_fit), ("--rank-gate", args.rank_gate),
                        ("--rank-pips", args.rank_pips), ("--shop-sets", args.shop_sets)):
        if value == "on" and args.dgx == "off":
            sys.exit(f"{flag} on needs the section .dgx (--dgx on)")
    exe = os.path.abspath(args.exe)
    if os.sep + "ia_" in exe or "/ia_" in exe:
        sys.exit("refusing to patch a pristine extraction (client/ia_*); use a working copy")
    try:
        resolve_profile(args.profile, args.host, args.server_host, args.client_bind)  # before any file is written
        check_data_suffix(args.data_suffix)
    except PatchError as e:
        sys.exit(str(e))
    with open(args.modulus, "rb") as f:
        modulus = f.read()
    if len(modulus) != 128:
        sys.exit(f"{args.modulus}: expected a 128-byte (1024-bit) modulus, got {len(modulus)}")
    orig = exe + ".orig"
    if not os.path.exists(orig):
        shutil.copy2(exe, orig)
        print(f"saved original as {orig}")
    with open(orig, "rb") as f:
        untouched = f.read()
    try:
        data, summary = patch_bytes(untouched, modulus, args.profile, args.host, args.server_host, args.client_bind,
                                    args.data_suffix, laa=args.laa == "on", preload=args.preload == "on",
                                    maptable=args.maptable == "on", rating=args.rating == "on",
                                    heaplocks=args.heap_locks == "on", numfmt=args.number_format == "on",
                                    averages=args.averages == "on", fade=args.fade == "on", dgx=args.dgx == "on",
                                    draggrab=args.drag_grab != "off", profilereload=args.profile_reload == "on",
                                    ownership=args.ownership == "on",
                                    fpscap=args.fps_cap != "off", pausekey=args.pause_key != "off",
                                    pausemenu=args.pause_menu != "off", afkhold=args.afk_hold != "off",
                                    pauseline=args.pause_line != "off", skinrow=args.skin_row == "on",
                                    monitor=args.monitor != "off", frontfit=args.front_fit != "off",
                                    rankgate=args.rank_gate != "off", rankpips=args.rank_pips != "off",
                                    allshapers=args.all_shapers == "on", shopsets=args.shop_sets != "off",
                                    quietbalance=args.quiet_balance == "on")
    except PatchError as e:
        sys.exit(str(e))
    with open(exe, "wb") as f:
        f.write(data)
    profile = "" if args.profile == "local" else f" (profile {args.profile})"
    print(f"patched {exe}{profile}: OTG3 CA modulus -> {args.modulus}, EA-name restriction cleared; {summary}")


if __name__ == "__main__":
    main(sys.argv)
