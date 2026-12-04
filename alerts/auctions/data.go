package auctions

import (
	"math/big"

	sdkmath "cosmossdk.io/math"
	sdk "github.com/cosmos/cosmos-sdk/types"
	auctiontypes "github.com/kava-labs/kava/x/auction/types"
	cdptypes "github.com/kava-labs/kava/x/cdp/types"
	hardtypes "github.com/kava-labs/kava/x/hard/types"
)

// AssetInfo defines the price and conversion factor of a specific asset
type AssetInfo struct {
	Price            sdk.Dec
	ConversionFactor sdkmath.Int
}

// AuctionData defines a map of AssetInfo and array of current auctions
type AuctionData struct {
	Assets   map[string]AssetInfo
	Auctions []auctiontypes.Auction
	// UnpricedMarkets maps each denom excluded from Assets to its spot market ID.
	UnpricedMarkets map[string]string
}

// GetAuctionData returns AuctionData for current auctions
func GetAuctionData(client AuctionClient) (*AuctionData, error) {
	// fetch chain info to get height
	info, err := client.GetInfo()
	if err != nil {
		return nil, err
	}

	// use height to get consistent state from rpc client
	height := info.LatestHeight

	return getAuctionDataAtHeight(client, height)
}

func getAuctionDataAtHeight(client AuctionClient, height int64) (*AuctionData, error) {
	prices, err := client.GetPrices(height)
	if err != nil {
		return nil, err
	}

	auctions, err := client.GetAuctions(height)
	if err != nil {
		return nil, err
	}

	cdpMarkets, err := client.GetCollateralParams(height)
	if err != nil {
		return nil, err
	}

	moneyMarkets, err := client.GetMoneyMarkets(height)
	if err != nil {
		return nil, err
	}

	markets := deduplicateMarkets(cdpMarkets, moneyMarkets)

	// map price data
	priceData := make(map[string]sdk.Dec)
	for _, price := range prices {
		priceData[price.MarketID] = price.Price
	}

	// loop markets and create AssetInfo
	assetInfo := make(map[string]AssetInfo)
	unpriced := make(map[string]string)
	for _, market := range markets {
		price := priceData[market.SpotMarketID]
		if price.IsNil() || !price.IsPositive() || market.ConversionFactor.IsNil() || !market.ConversionFactor.IsPositive() {
			unpriced[market.Denom] = market.SpotMarketID
			continue
		}
		assetInfo[market.Denom] = AssetInfo{
			Price:            price,
			ConversionFactor: market.ConversionFactor,
		}
	}

	return &AuctionData{
		Assets:          assetInfo,
		Auctions:        auctions,
		UnpricedMarkets: unpriced,
	}, nil
}

func deduplicateMarkets(cdpMarkets cdptypes.CollateralParams, hardMarkets hardtypes.MoneyMarkets) []auctionMarket {
	seenDenoms := make(map[string]bool)

	markets := make([]auctionMarket, 0)

	for _, cdpMarket := range cdpMarkets {
		_, seen := seenDenoms[cdpMarket.Denom]
		if seen {
			continue
		}
		markets = append(markets, auctionMarket{cdpMarket.Denom, cdpMarket.SpotMarketID, cdpConversionFactor(cdpMarket.ConversionFactor)})
		seenDenoms[cdpMarket.Denom] = true
	}
	for _, hardMarket := range hardMarkets {
		_, seen := seenDenoms[hardMarket.Denom]
		if seen {
			continue
		}
		markets = append(markets, auctionMarket{hardMarket.Denom, hardMarket.SpotMarketID, hardMarket.ConversionFactor})
		seenDenoms[hardMarket.Denom] = true
	}
	return markets
}

func cdpConversionFactor(exponent sdk.Int) sdk.Int {
	// 10^77 is the largest power of ten that fits in an SDK integer.
	if exponent.IsNil() || exponent.IsNegative() || exponent.GT(sdk.NewInt(77)) {
		return sdk.Int{}
	}
	return sdk.NewIntFromBigInt(new(big.Int).Exp(big.NewInt(10), exponent.BigInt(), nil))
}

type auctionMarket struct {
	Denom            string
	SpotMarketID     string
	ConversionFactor sdkmath.Int
}
