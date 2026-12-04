package auctions

import (
	"fmt"
	"time"

	sdk "github.com/cosmos/cosmos-sdk/types"
	auctiontypes "github.com/kava-labs/kava/x/auction/types"
)

// AuctionInfo contains information about an auction
type AuctionInfo struct {
	ID     uint64
	Bidder sdk.AccAddress
	Amount sdk.Coin
}

// AuctionInfos is an array of AuctionInfo
type AuctionInfos []AuctionInfo

// AuctionLotValue is the USD value of the lots that could be priced in a snapshot.
type AuctionLotValue struct {
	KnownUSD   sdk.Dec
	PricedLots int
	TotalLots  int
}

// SummarizeAuctionLots values each lot independently of its auction's bid.
func SummarizeAuctionLots(data *AuctionData) AuctionLotValue {
	value := AuctionLotValue{KnownUSD: sdk.ZeroDec(), TotalLots: len(data.Auctions)}
	for _, auction := range data.Auctions {
		lot := auction.GetLot()
		assetInfo, ok := data.Assets[lot.Denom]
		if !ok {
			continue
		}

		usdValue := CalculateUSDValue(lot, assetInfo)
		value.KnownUSD = value.KnownUSD.Add(usdValue)
		value.PricedLots++
	}
	return value
}

// CalculateTotalAuctionsUSDValue requires a complete valuation. Use SummarizeAuctionLots
// for the known value and coverage when the pricefeed is incomplete.
func CalculateTotalAuctionsUSDValue(data *AuctionData) (sdk.Dec, error) {
	value := SummarizeAuctionLots(data)
	if value.PricedLots < value.TotalLots {
		return sdk.Dec{}, fmt.Errorf("could only price %d of %d auction lots", value.PricedLots, value.TotalLots)
	}
	return value.KnownUSD, nil
}

// CalculateUSDValue calculates the USD value of a given Coin and AssetInfo
func CalculateUSDValue(coin sdk.Coin, assetInfo AssetInfo) sdk.Dec {
	return coin.Amount.ToLegacyDec().Quo(assetInfo.ConversionFactor.ToLegacyDec()).Mul(assetInfo.Price)
}

func CheckInefficientAuctions(data *AuctionData, thresholdUSD, thresholdRatio sdk.Dec, thresholdTime time.Duration) ([]auctiontypes.Auction, error) {
	inefficientAuctions := []auctiontypes.Auction{}
	for _, auction := range data.Auctions {
		// check if the time remaining on the auction is below the threshold
		endTime := auction.GetEndTime()
		timeRemaining := time.Until(endTime)
		if timeRemaining > thresholdTime {
			continue
		}

		// check that the lot USD value is above the threshold
		lot := auction.GetLot()
		lotAssetInfo, ok := data.Assets[lot.Denom]
		if !ok {
			continue
		}
		usdValueLot := CalculateUSDValue(lot, lotAssetInfo)
		if usdValueLot.IsZero() || usdValueLot.LT(thresholdUSD) {
			continue
		}

		// check that the bidUSD:lotUSD ratio is below the threshold
		bid := auction.GetBid()
		bidAssetInfo, ok := data.Assets[bid.Denom]
		if !ok {
			continue
		}
		usdValueBid := CalculateUSDValue(bid, bidAssetInfo)
		ratio := usdValueBid.Quo(usdValueLot)
		if ratio.GTE(thresholdRatio) {
			continue
		}
		inefficientAuctions = append(inefficientAuctions, auction)

	}
	return inefficientAuctions, nil
}
