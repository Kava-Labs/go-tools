package auctions

import (
	"errors"
	"testing"
	"time"

	sdk "github.com/cosmos/cosmos-sdk/types"
	auctiontypes "github.com/kava-labs/kava/x/auction/types"
	cdptypes "github.com/kava-labs/kava/x/cdp/types"
	hardtypes "github.com/kava-labs/kava/x/hard/types"
	pricefeedtypes "github.com/kava-labs/kava/x/pricefeed/types"
	"github.com/stretchr/testify/require"
)

type auctionFixture struct {
	auctions     []auctiontypes.Auction
	prices       pricefeedtypes.CurrentPriceResponses
	priceErr     error
	collateral   cdptypes.CollateralParams
	moneyMarkets hardtypes.MoneyMarkets
}

func (f auctionFixture) GetInfo() (*InfoResponse, error) {
	return &InfoResponse{LatestHeight: 100}, nil
}

func (f auctionFixture) GetPrices(int64) (pricefeedtypes.CurrentPriceResponses, error) {
	return f.prices, f.priceErr
}

func (f auctionFixture) GetAuctions(int64) ([]auctiontypes.Auction, error) {
	return f.auctions, nil
}

func (f auctionFixture) GetCollateralParams(int64) (cdptypes.CollateralParams, error) {
	return f.collateral, nil
}

func (f auctionFixture) GetMoneyMarkets(int64) (hardtypes.MoneyMarkets, error) {
	return f.moneyMarkets, nil
}

func TestAuctionAlertsWithMissingPrice(t *testing.T) {
	endTime := time.Now().Add(time.Minute)
	auction := func(id uint64, lotDenom, bidDenom string) auctiontypes.Auction {
		return &auctiontypes.CollateralAuction{BaseAuction: auctiontypes.BaseAuction{
			ID: id, EndTime: endTime, Lot: sdk.NewInt64Coin(lotDenom, 100e6), Bid: sdk.NewInt64Coin(bidDenom, 10e6),
		}}
	}
	prices := pricefeedtypes.CurrentPriceResponses{
		{MarketID: "kava:usd", Price: sdk.OneDec()},
		{MarketID: "usdx:usd", Price: sdk.OneDec()},
	}
	auctions := []auctiontypes.Auction{
		auction(1, "ukava", "usdx"), auction(2, "swp", "usdx"),
		auction(3, "ukava", "swp"), auction(4, "ukava", "usdx"),
	}
	fixture := auctionFixture{
		collateral: cdptypes.CollateralParams{
			{Denom: "ukava", SpotMarketID: "kava:usd", ConversionFactor: sdk.NewInt(6)},
		},
		moneyMarkets: hardtypes.MoneyMarkets{
			{Denom: "swp", SpotMarketID: "swp:usd", ConversionFactor: sdk.NewInt(1e6)},
			{Denom: "usdx", SpotMarketID: "usdx:usd", ConversionFactor: sdk.NewInt(1e6)},
		},
	}

	for _, tc := range []struct {
		name     string
		auctions []auctiontypes.Auction
		prices   pricefeedtypes.CurrentPriceResponses
		wantIDs  []uint64
		priced   int
	}{
		{"unused missing market", auctions[:1], prices, []uint64{1}, 1},
		{"missing lot and bid", auctions, prices, []uint64{1, 4}, 3},
		{"zero quote", auctions, append(prices, pricefeedtypes.CurrentPriceResponse{MarketID: "swp:usd", Price: sdk.ZeroDec()}), []uint64{1, 4}, 3},
		{"no prices", auctions, nil, nil, 0},
		{"price restored", auctions, append(prices, pricefeedtypes.CurrentPriceResponse{MarketID: "swp:usd", Price: sdk.OneDec()}), []uint64{1, 2, 3, 4}, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture.auctions, fixture.prices = tc.auctions, tc.prices
			data, err := GetAuctionData(fixture)
			require.NoError(t, err)
			require.Equal(t, tc.auctions, data.Auctions)
			if _, priced := data.Assets["swp"]; !priced {
				require.Equal(t, "swp:usd", data.UnpricedMarkets["swp"])
			} else {
				require.Empty(t, data.UnpricedMarkets)
			}
			matches, err := CheckInefficientAuctions(data, sdk.NewDec(100), sdk.MustNewDecFromStr("0.5"), time.Hour)
			require.NoError(t, err)
			var ids []uint64
			for _, match := range matches {
				ids = append(ids, match.GetID())
			}
			require.Equal(t, tc.wantIDs, ids)
			value := SummarizeAuctionLots(data)
			require.Equal(t, len(tc.auctions), value.TotalLots)
			require.Equal(t, tc.priced, value.PricedLots)
			require.Equal(t, sdk.NewDec(100*int64(tc.priced)), value.KnownUSD)
			total, err := CalculateTotalAuctionsUSDValue(data)
			if tc.priced == len(tc.auctions) {
				require.NoError(t, err)
				require.Equal(t, value.KnownUSD, total)
			} else {
				require.Error(t, err)
			}
		})
	}
}

func TestInvalidConversionFactors(t *testing.T) {
	fixture := auctionFixture{
		prices:       pricefeedtypes.CurrentPriceResponses{{MarketID: "swp:usd", Price: sdk.OneDec()}},
		collateral:   cdptypes.CollateralParams{{Denom: "badcdp", SpotMarketID: "swp:usd", ConversionFactor: sdk.NewInt(-1)}},
		moneyMarkets: hardtypes.MoneyMarkets{{Denom: "swp", SpotMarketID: "swp:usd", ConversionFactor: sdk.ZeroInt()}},
	}
	data, err := GetAuctionData(fixture)
	require.NoError(t, err)
	require.Empty(t, data.Assets)
	require.Equal(t, map[string]string{"badcdp": "swp:usd", "swp": "swp:usd"}, data.UnpricedMarkets)
}

func TestAuctionPricefeedError(t *testing.T) {
	rpcErr := errors.New("pricefeed unavailable")
	data, err := GetAuctionData(auctionFixture{priceErr: rpcErr})
	require.ErrorIs(t, err, rpcErr)
	require.Nil(t, data)
}
