Custom skins (@VERSION@)

Put custom skin packages here: a skin package is a folder named <shaper>_<skin> (for example kindra_example) that
holds only its maker's work (texts, colours, paint, extra pieces, effect colours, its card); everything else is built
from your own game files. An empty folder is a skin too: a copy of the shaper's base skin under its own name. The
release comes without any skin. The format: docs/development/skin-packages.md in the source code.

- Server operators: making your skins and checking their quality is up to you. Copy the package here, then start
  Start-Server again. Its setup builds the skin from your own game files into the match hosts' copy, and the server
  offers it in shaper select to the accounts that own it: admins, the accounts an admin granted it on the website's
  admin page, the players who bought it with Waypoints (only when store.ini gives it a price; otherwise it is
  held: nobody can buy it), or everyone (skins_free in Start-Server.ini). custom_skins in Start-Server.ini picks
  which packages are offered, and in which order (a shaper shows at most five skins, its own included). The server
  hands its skins to the players' Start-Client at their login (serve_skins), and offers a skin in a game only when
  every player's game holds it in the server's version.
- Players: when you log in to a server that offers skins, Start-Client downloads them here and checks them
  (skin_download in Start-Client.ini); its next start builds the skins of the server you last logged in to that
  offers skins, and your own packages here, into your game. A package with a delivered.txt came from a server; delete
  that file to keep it as your own. On This PC every skin here is yours.

A package that can't be built is left out with a line in the setup's output saying why. Removing a package
removes the skin from the game at the next start.
