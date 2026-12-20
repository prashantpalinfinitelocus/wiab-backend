package middleware

import (
	"net"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/Infinite-Locus-Product/wiab-be/internal/domain"
)

const clientIPKey = "client_ip"

// ClientIP is the address to rate-limit and log: the edge's client-IP header when it is trusted and valid,
// else Gin's view (which honours X-Forwarded-For only from TRUSTED_PROXIES).
func ClientIP(c *gin.Context) string {
	if v := c.GetString(clientIPKey); v != "" {
		return domain.LogSafe(v)
	}
	return domain.LogSafe(c.ClientIP())
}

// EdgeIP reads the load balancer's client-IP header. Enable it only behind a proxy that overwrites the header,
// otherwise any caller could pick their own rate-limit key. The web server forwards the browser's IP this way.
func EdgeIP(enabled bool, header string) gin.HandlerFunc {
	return func(c *gin.Context) {
		ip := c.ClientIP()
		if enabled && header != "" {
			if v := c.Request.Header.Values(header); len(v) > 0 {
				if parsed := net.ParseIP(strings.TrimSpace(v[len(v)-1])); parsed != nil {
					ip = parsed.String()
				}
			}
		}
		c.Set(clientIPKey, ip)
		c.Next()
	}
}
