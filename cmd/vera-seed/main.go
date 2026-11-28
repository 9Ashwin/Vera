package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"

	"github.com/9Ashwin/vera/internal/boot"
	"github.com/9Ashwin/vera/internal/config"
)

func main() {
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	cfg.SeedDemoData = false // invoke explicitly below so we print the exact summary
	ctx := context.Background()
	app, err := boot.New(ctx, cfg, boot.Options{})
	if err != nil {
		log.Fatalf("boot vera: %v", err)
	}
	defer app.Close(ctx)

	summary, err := boot.SeedShowcaseDemoData(ctx, app)
	if err != nil {
		log.Fatalf("seed showcase demo data: %v", err)
	}
	out, _ := json.MarshalIndent(summary, "", "  ")
	fmt.Println(string(out))
	os.Exit(0)
}
