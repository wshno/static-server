package staticserver

import (
	"fmt"
	"net"
	"net/http"
	"time"
)

// Healthcheck requests / from the server that listens on listen, an address as in Config.Listen. It returns an
// error if there is no answer or a 5xx. It is for a container HEALTHCHECK in an image without a shell or curl.
func Healthcheck(listen string) error {
	host, port, err := net.SplitHostPort(listen)
	if err != nil {
		return err
	}
	if host == "" || host == "0.0.0.0" || host == "::" {
		host = "127.0.0.1"
	}
	client := http.Client{Timeout: 5 * time.Second}
	resp, err := client.Head("http://" + net.JoinHostPort(host, port) + "/")
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode >= 500 {
		return fmt.Errorf("healthcheck: %s", resp.Status)
	}
	return nil
}
