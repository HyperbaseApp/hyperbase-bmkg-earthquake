package collector

import (
	"net/http"
	"time"
)

// Without a timeout, one hung connection would stop the collector for good.
var client = &http.Client{Timeout: 30 * time.Second}
