package main

import (
	"log"
	"os"

	"github.com/abearinatrap/webhookLog"
)

func main() {
	key := os.Getenv("DISCORD_WEBHOOK_KEY")
	if key == "" {
		log.Fatal("Set DISCORD_WEBHOOK_KEY to the webhook ID/token pair")
	}

	logger := webhookLog.NewDefaultLogger("Example", key)
	defer logger.Close()

	logger.SetLevel(webhookLog.Debug)
	logger.Info("Logging setup complete")
	logger.Debugf("Processed %d events", 42)
}
