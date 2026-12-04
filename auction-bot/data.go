package main

import (
	"context"
	"math/big"
	"strconv"

	sdk "github.com/cosmos/cosmos-sdk/types"
	grpctypes "github.com/cosmos/cosmos-sdk/types/grpc"
	auctiontypes "github.com/kava-labs/kava/x/auction/types"
	cdptypes "github.com/kava-labs/kava/x/cdp/types"
	hardtypes "github.com/kava-labs/kava/x/hard/types"
	"github.com/kava-labs/kava/x/pricefeed/types"
	"google.golang.org/grpc/metadata"
)

type AssetInfo struct {
	Price            sdk.Dec
	ConversionFactor sdk.Int
}

type AuctionData struct {
	Assets          map[string]AssetInfo
	Auctions        []auctiontypes.Auction
	BidIncrement    sdk.Dec
	UnpricedMarkets map[string]string // denom to spot market ID
}

func GetAuctionData(client GrpcClient, priceOverrides map[string]sdk.Dec) (*AuctionData, error) {
	// fetch latest block to get height
	latestHeight, err := client.LatestHeight()
	if err != nil {
		return nil, err
	}

	pricesRes, err := client.Pricefeed.Prices(ctxAtHeight(latestHeight), &types.QueryPricesRequest{})
	if err != nil {
		return nil, err
	}

	auctions, err := client.AllAuctions(ctxAtHeight(latestHeight))
	if err != nil {
		return nil, err
	}

	cdpParamsRes, err := client.Cdp.Params(ctxAtHeight(latestHeight), &cdptypes.QueryParamsRequest{})
	if err != nil {
		return nil, err
	}

	hardParamsRes, err := client.Hard.Params(ctxAtHeight(latestHeight), &hardtypes.QueryParamsRequest{})
	if err != nil {
		return nil, err
	}

	markets := deduplicateMarkets(cdpParamsRes.Params.CollateralParams, hardParamsRes.Params.MoneyMarkets)
	return buildAuctionData(auctions, markets, pricesRes.Prices, priceOverrides), nil
}

func buildAuctionData(
	auctions []auctiontypes.Auction,
	markets []auctionMarket,
	prices types.CurrentPriceResponses,
	priceOverrides map[string]sdk.Dec,
) *AuctionData {
	priceData := make(map[string]sdk.Dec)
	for _, price := range prices {
		priceData[price.MarketID] = price.Price
	}

	// loop markets and create AssetInfo
	assetInfo := make(map[string]AssetInfo)
	unpriced := make(map[string]string)
	for _, market := range markets {
		price := priceData[market.SpotMarketID]
		if override, ok := priceOverrides[market.Denom]; ok {
			price = override
		}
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
		BidIncrement:    sdk.MustNewDecFromStr("0.01"), // TODO could fetch increment from chain
		UnpricedMarkets: unpriced,
	}
}

func ctxAtHeight(height int64) context.Context {
	heightStr := strconv.FormatInt(height, 10)
	return metadata.AppendToOutgoingContext(context.Background(), grpctypes.GRPCBlockHeightHeader, heightStr)
}

func deduplicateMarkets(cdpMarkets cdptypes.CollateralParams, hardMarkets hardtypes.MoneyMarkets) []auctionMarket {
	seenDenoms := make(map[string]bool)

	markets := []auctionMarket{}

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
	ConversionFactor sdk.Int
}
