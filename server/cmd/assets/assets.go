// Package assets holds the project's own marks for the programs: the icon (dawngate.ico, linked into Start-Client.exe
// and Start-Server.exe through each command's .syso) and, once the project has one, the emblem the launcher's page shows
// before its wordmark (emblem.svg or emblem.png; without it the wordmark stands alone), and splash.png, the loading logo
// Start-Client shows until the launcher's window is drawn (the emblem over the wordmark, drawn from
// emblem.svg). Only the project's own work belongs here: never a picture of the game's or the official
// logo.
package assets

import "embed"

// FS is this folder's files.
//
//go:embed *
var FS embed.FS
