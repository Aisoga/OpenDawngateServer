package blaze

// Waypoints that come from an admin as notifications. The exe patch quietbalance takes out the client's own "Waypoints
// balance has increased", which announced every growth of the balance, so the server says what a game doesn't pay: a
// gift and a refund. The records are the ring of a game's notifications (waypointnotes.go), with the notification flag
// alone.

// waypointGiftSeconds is how long the client keeps a gift's or a refund's record: a notice's time. A player who is in a
// match then sees it back in the main menu, however long the match lasts (a game's own come when it is over).
const waypointGiftSeconds = BroadcastSeconds

// NotifyWaypointsGiven tells account user that an admin gave it n Waypoints; call it once the change is stored. It
// returns whether the player was told: false when it isn't online, or for n below 1 (taking Waypoints says nothing).
func (s *Server) NotifyWaypointsGiven(user, n int64) bool {
	return s.notifyWaypointGift(user, n, "You received "+waypointCount(n)+".")
}

// NotifyWaypointsRefunded tells account user that a purchase was refunded with n Waypoints (as NotifyWaypointsGiven).
func (s *Server) NotifyWaypointsRefunded(user, n int64) bool {
	return s.notifyWaypointGift(user, n, "You got "+waypointCount(n)+" back.")
}

// notifyWaypointGift sends text to the account's newest logged-in connection.
func (s *Server) notifyWaypointGift(user, n int64, text string) bool {
	if n <= 0 {
		return false
	}
	var c *Conn
	s.live.mu.Lock()
	for _, ls := range s.live.byUser[user] {
		if ls.persona != 0 {
			c = ls.conn
		}
	}
	s.live.mu.Unlock()
	if c == nil {
		return false
	}
	s.Log.Logf("blaze", "account %d: notification %q sent (record %s)", user, text,
		s.sendWaypointNotes(c, []string{text}, waypointGiftSeconds))
	return true
}
