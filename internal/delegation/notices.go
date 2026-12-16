package delegation

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"
)

// One sender per host. Completion never waits for an external receiver.
func (d *Service) startNotices(send func(Status)) {
	d.notices = make(chan Status, 32)
	d.wg.Go(func() {
		for d.ctx.Err() == nil {
			select {
			case <-d.ctx.Done():
				return
			case s := <-d.notices:
				send(s)
			}
		}
	})
}

func (d *Service) notify(s Status) {
	if d.cfg.Webhook == "" {
		return
	}
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: noRedirect}
	if err := sendNotice(d.ctx, client, d.cfg.Webhook, os.Getenv("OPCODE_WEBHOOK_SECRET"), s); err != nil {
		log.Printf("task=%s webhook delivery failed", s.ID)
	}
}

func sendNotice(ctx context.Context, client *http.Client, dest, secret string, s Status) error {
	s.Error = ""
	body, _ := json.Marshal(s)
	req, err := http.NewRequestWithContext(ctx, "POST", dest, bytes.NewReader(body))
	if err != nil {
		return err
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Opcode-Signature", fmt.Sprintf("sha256=%x", mac.Sum(nil)))
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("notification rejected")
	}
	return nil
}
