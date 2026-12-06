package market

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const bnmBaseURL = "https://www.bnm.md/en/official_exchange_rates"

// BNMClient citește cursul oficial al Băncii Naționale a Moldovei.
type BNMClient struct {
	http    *http.Client
	baseURL string
}

func NewBNMClient() *BNMClient {
	return &BNMClient{http: &http.Client{Timeout: 20 * time.Second}, baseURL: bnmBaseURL}
}

// WithBaseURL schimbă adresa (teste).
func (c *BNMClient) WithBaseURL(baseURL string) *BNMClient {
	c.baseURL = baseURL
	return c
}

type bnmRates struct {
	Valutes []struct {
		CharCode string `xml:"CharCode"`
		Nominal  string `xml:"Nominal"`
		Value    string `xml:"Value"`
	} `xml:"Valute"`
}

// EURRate întoarce câți lei moldovenești costă un euro la data cerută (cursul în vigoare atunci).
func (c *BNMClient) EURRate(ctx context.Context, date time.Time) (float64, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet,
		c.baseURL+"?get_xml=1&date="+date.Format("02.01.2006"), nil)
	if err != nil {
		return 0, err
	}
	request.Header.Set("User-Agent", userAgent)
	response, err := c.http.Do(request)
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return 0, err
	}
	if response.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("status %d", response.StatusCode)
	}
	return ParseBNMEuroRate(body)
}

// ParseBNMEuroRate scoate cursul euro din XML-ul BNM (valoarea împărțită la nominal).
func ParseBNMEuroRate(body []byte) (float64, error) {
	var rates bnmRates
	if err := xml.Unmarshal(body, &rates); err != nil {
		return 0, err
	}
	for _, valute := range rates.Valutes {
		if strings.TrimSpace(valute.CharCode) != "EUR" {
			continue
		}
		value, err := strconv.ParseFloat(strings.ReplaceAll(strings.TrimSpace(valute.Value), ",", "."), 64)
		if err != nil || value <= 0 {
			return 0, fmt.Errorf("invalid EUR rate %q", valute.Value)
		}
		nominal, err := strconv.ParseFloat(strings.TrimSpace(valute.Nominal), 64)
		if err != nil || nominal <= 0 {
			nominal = 1
		}
		return math.Round(value/nominal*10000) / 10000, nil
	}
	return 0, fmt.Errorf("EUR rate missing")
}
