package price

import "example.org/dispatch/zone"

func Print(ticket zone.Ticket) string { return ticket.Label }
