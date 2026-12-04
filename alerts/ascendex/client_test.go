package ascendex

import (
	"io"
	"net/http"
	"strings"
	"testing"

	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAscendexClient(t *testing.T) {
	client := NewAscendexHttpClient()
	client.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, http.MethodGet, r.Method)
		require.Equal(t, "/api/pro/v1/ticker", r.URL.Path)
		require.Equal(t, "USDX/USDT", r.URL.Query().Get("symbol"))
		const ticker = `{"code":0,"data":{"symbol":"USDX/USDT","open":"0.98","close":"0.97","high":"0.99","low":"0.95","volume":"42","ask":["0.98","3"],"bid":["0.96","4"]}}`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(ticker))}, nil
	})
	summary, err := client.Ticker("USDX/USDT")
	require.NoError(t, err)
	dec := sdk.MustNewDecFromStr
	require.Equal(t, SymbolSummary{
		Symbol: "USDX/USDT", Open: dec("0.98"), Close: dec("0.97"),
		High: dec("0.99"), Low: dec("0.95"), Volume: dec("42"),
		Ask: []sdk.Dec{dec("0.98"), dec("3")}, Bid: []sdk.Dec{dec("0.96"), dec("4")},
	}, summary)
}

func TestAscendexMockClient(t *testing.T) {
	client := NewAscendexMockClient()
	summary, err := client.Ticker("USDX/USDT")
	require.NoError(t, err)

	assert.Equal(t, SymbolSummary{
		Symbol: "USDX/USDT",
		Open:   sdk.MustNewDecFromStr("0.9721"),
		Close:  sdk.MustNewDecFromStr("0.9617"),
		High:   sdk.MustNewDecFromStr("0.999"),
		Low:    sdk.MustNewDecFromStr("0.9321"),
		Volume: sdk.MustNewDecFromStr("168914"),
		Ask: []sdk.Dec{
			sdk.MustNewDecFromStr("0.9638"),
			sdk.MustNewDecFromStr("2852.2"),
		},
		Bid: []sdk.Dec{
			sdk.MustNewDecFromStr("0.9569"),
			sdk.MustNewDecFromStr("8.5"),
		},
	}, summary)
}
