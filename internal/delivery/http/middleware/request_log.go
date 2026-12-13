package middleware

import (
	"fmt"
	"io"
	"regexp"
	"time"

	"github.com/gin-gonic/gin"
)

// tokenInPath: tokenul din linkul de resetare a parolei și parametrul `token`, pe care paginile
// rămase deschise dintr-o versiune veche îl mai trimit la notificări.
var tokenInPath = regexp.MustCompile(`(/auth/reset-password/|[?&]token=)[^&?]+`)

func hideToken(path string) string {
	return tokenInPath.ReplaceAllString(path, "${1}ascuns")
}

// RequestLog e jurnalul obișnuit al Gin, cu tokenurile din adresă ascunse (T147): cine citește
// jurnalul nu trebuie să poată intra în contul cuiva.
func RequestLog(out io.Writer) gin.HandlerFunc {
	return gin.LoggerWithConfig(gin.LoggerConfig{Output: out, Formatter: func(p gin.LogFormatterParams) string {
		var statusColor, methodColor, resetColor, latencyColor string
		if p.IsOutputColor() {
			statusColor, methodColor, resetColor, latencyColor = p.StatusCodeColor(), p.MethodColor(), p.ResetColor(), p.LatencyColor()
		}
		switch {
		case p.Latency > time.Minute:
			p.Latency = p.Latency.Truncate(10 * time.Second)
		case p.Latency > time.Second:
			p.Latency = p.Latency.Truncate(10 * time.Millisecond)
		case p.Latency > time.Millisecond:
			p.Latency = p.Latency.Truncate(10 * time.Microsecond)
		}
		return fmt.Sprintf("[GIN] %v |%s %3d %s|%s %8v %s| %15s |%s %-7s %s %#v\n%s",
			p.TimeStamp.Format("2006/01/02 - 15:04:05"),
			statusColor, p.StatusCode, resetColor,
			latencyColor, p.Latency, resetColor,
			p.ClientIP,
			methodColor, p.Method, resetColor,
			hideToken(p.Path), p.ErrorMessage)
	}})
}
