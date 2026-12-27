package cli

import "fmt"

// cmdReopen returns a done or cancelled ticket to ready. The server accepts it
// only from an owner key, so HADRON_API_KEY must be one.
func cmdReopen(c *Client, base string, args []string) error {
	const usage = "usage: hadron reopen <ticket-id> --reason=\"why the ticket is open again\" (needs an owner key)"
	if len(args) < 1 {
		return fmt.Errorf("%s", usage)
	}
	reason := parseFlags(args[1:])["reason"]
	if reason == "" {
		return fmt.Errorf("--reason is required\n%s", usage)
	}

	data, err := c.Post(base+"/tickets/"+args[0]+"/reopen", map[string]string{"reason": reason})
	if err != nil {
		return err
	}
	return printTicketSummary(data)
}
