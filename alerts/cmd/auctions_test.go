package cmd

import (
	"testing"

	sdk "github.com/cosmos/cosmos-sdk/types"
	"github.com/kava-labs/go-tools/alerts/auctions"
	"github.com/stretchr/testify/require"
)

func TestCollateralValueMessage(t *testing.T) {
	for _, tc := range []struct {
		name           string
		usd, threshold string
		priced, total  int
		message        string
		alert          bool
	}{
		{"below threshold", "99.99", "100", 2, 3, "Known collateral value: at least $99 (2 of 3 lots priced)", false},
		{"at threshold", "100.50", "100.50", 2, 3, "Known collateral value: at least $100 (2 of 3 lots priced)", true},
		{"fully priced", "101", "100", 3, 3, "Total collateral value: $101", true},
		{"no lots priced", "0", "0", 0, 3, "Collateral value unavailable (0 of 3 lots priced)", false},
		{"no auctions", "0", "0", 0, 0, "Total collateral value: $0", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			value := auctions.AuctionLotValue{KnownUSD: sdk.MustNewDecFromStr(tc.usd), PricedLots: tc.priced, TotalLots: tc.total}
			msg, alert := collateralValueMessage(value, sdk.MustNewDecFromStr(tc.threshold))
			require.Equal(t, tc.message, msg)
			require.Equal(t, tc.alert, alert)
		})
	}
}
