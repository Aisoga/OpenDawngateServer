package dgserver

import (
	"errors"
	"fmt"
	"math"
)

// applyResetFlags checks the economy reset's flags (ECON7; blaze/reset.go) and takes the gift's numbers: the reset only
// with the economy on (it takes away the skins and wards the economy sells; without the economy nothing would sell
// them again), each number a whole number up to 2^32-1. cfg.economy is decided before this runs.
func applyResetFlags(cfg *config, gift, perGame, gamesCap uint) error {
	if cfg.reset.Enabled && !cfg.economy {
		return errors.New("--economy-reset needs --economy on: the reset takes away the skins and wards the economy " +
			"sells, so it runs only with the economy on (nothing was changed)")
	}
	for _, v := range []struct {
		name string
		val  uint
	}{{"economy-reset-gift", gift}, {"economy-reset-gift-per-game", perGame}, {"economy-reset-gift-games-cap", gamesCap}} {
		if uint64(v.val) > math.MaxUint32 {
			return fmt.Errorf("--%s must be at most %d", v.name, uint64(math.MaxUint32))
		}
	}
	cfg.reset.Gift, cfg.reset.PerGame, cfg.reset.GamesCap = uint32(gift), uint32(perGame), uint32(gamesCap)
	return nil
}
