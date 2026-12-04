package auctions

import (
	"testing"
	"time"

	sdk "github.com/cosmos/cosmos-sdk/types"
	auctiontypes "github.com/kava-labs/kava/x/auction/types"
	"github.com/stretchr/testify/require"
)

func TestAuctionsTotal(t *testing.T) {
	if testing.Short() {
		t.Skip("requires the historical Kava gRPC endpoint")
	}
	usdValue, err := sdk.NewDecFromStr("0.000001705763333334")
	require.NoError(t, err)

	data, err := getAuctionDataAtHeight(dataQueryClient, 11800020)
	require.NoError(t, err)

	totalValue, err := CalculateTotalAuctionsUSDValue(data)
	require.NoError(t, err)

	require.True(t, totalValue.Equal(usdValue))
}

func TestInefficientAuctionThresholds(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		name             string
		lot, bid, minLot int64
		remaining        time.Duration
		alert            bool
	}{
		{"lot meets minimum", 100, 49, 100, time.Minute, true},
		{"lot below minimum", 99, 1, 100, time.Minute, false},
		{"ratio equals limit", 100, 50, 100, time.Minute, false},
		{"plenty of time left", 100, 1, 100, 2 * time.Hour, false},
		{"no bids yet", 100, 0, 100, time.Minute, true},
		{"zero lot value", 0, 0, 0, time.Minute, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			auction := &auctiontypes.CollateralAuction{BaseAuction: auctiontypes.BaseAuction{
				ID: 1, EndTime: now.Add(tc.remaining),
				Lot: sdk.NewInt64Coin("ukava", tc.lot), Bid: sdk.NewInt64Coin("usdx", tc.bid),
			}}
			dollar := AssetInfo{Price: sdk.OneDec(), ConversionFactor: sdk.OneInt()}
			data := &AuctionData{Auctions: []auctiontypes.Auction{auction}, Assets: map[string]AssetInfo{"ukava": dollar, "usdx": dollar}}
			got, err := CheckInefficientAuctions(data, sdk.NewDec(tc.minLot), sdk.MustNewDecFromStr("0.5"), time.Hour)
			require.NoError(t, err)
			if tc.alert {
				require.Equal(t, []auctiontypes.Auction{auction}, got)
			} else {
				require.Empty(t, got)
			}
		})
	}
}
