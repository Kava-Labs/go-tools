package main

import (
	"context"
	"errors"
	"net"
	"sync/atomic"
	"testing"
	"time"

	tmproto "github.com/cometbft/cometbft/proto/tendermint/types"
	"github.com/cosmos/cosmos-sdk/client/grpc/tmservice"
	"github.com/cosmos/cosmos-sdk/codec"
	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	sdk "github.com/cosmos/cosmos-sdk/types"
	grpctypes "github.com/cosmos/cosmos-sdk/types/grpc"
	"github.com/cosmos/cosmos-sdk/types/query"
	"github.com/kava-labs/kava/app"
	auctiontypes "github.com/kava-labs/kava/x/auction/types"
	cdptypes "github.com/kava-labs/kava/x/cdp/types"
	hardtypes "github.com/kava-labs/kava/x/hard/types"
	pricefeedtypes "github.com/kava-labs/kava/x/pricefeed/types"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
)

func TestBidsWithMissingPrice(t *testing.T) {
	collateral := func(id uint64, lotDenom, bidDenom string, currentBid int64) auctiontypes.Auction {
		return &auctiontypes.CollateralAuction{
			BaseAuction: auctiontypes.BaseAuction{ID: id, Lot: c(lotDenom, 100e6), Bid: c(bidDenom, currentBid)},
			MaxBid:      c(bidDenom, 10e6), CorrespondingDebt: c("debt", 10e6),
		}
	}
	debt := func(id uint64, lotDenom, bidDenom string) auctiontypes.Auction {
		return &auctiontypes.DebtAuction{CorrespondingDebt: c("debt", 10e6), BaseAuction: auctiontypes.BaseAuction{
			ID: id, Lot: c(lotDenom, 100e6), Bid: c(bidDenom, 10e6),
		}}
	}
	auctions := []auctiontypes.Auction{
		collateral(1, "ukava", "usdx", 0),
		collateral(2, "swp", "usdx", 0), collateral(3, "ukava", "swp", 0),
		collateral(4, "swp", "usdx", 10e6), collateral(5, "ukava", "swp", 10e6),
		debt(6, "swp", "usdx"), debt(7, "ukava", "swp"),
		collateral(8, "ukava", "usdx", 10e6), debt(9, "ukava", "usdx"),
		debt(10, "unknown", "usdx"),
		collateral(11, USTDenom, "usdx", 0),
		&auctiontypes.SurplusAuction{BaseAuction: auctiontypes.BaseAuction{ID: 12, Lot: c("ukava", 100e6), Bid: c("usdx", 10e6)}},
	}
	cdpMarkets := cdptypes.CollateralParams{
		{Denom: "ukava", SpotMarketID: "kava:usd", ConversionFactor: sdk.NewInt(6)},
	}
	hardMarkets := hardtypes.MoneyMarkets{
		{Denom: "usdx", SpotMarketID: "usdx:usd", ConversionFactor: sdk.NewInt(1e6)},
		{Denom: "swp", SpotMarketID: "swp:usd", ConversionFactor: sdk.NewInt(1e6)},
		{Denom: USTDenom, SpotMarketID: "ust:usd", ConversionFactor: sdk.NewInt(1e6)},
		// The CDP market supplies the conversion factor for duplicated denoms.
		{Denom: "ukava", SpotMarketID: "other:usd", ConversionFactor: sdk.OneInt()},
	}
	prices := pricefeedtypes.CurrentPriceResponses{
		{MarketID: "kava:usd", Price: sdk.OneDec()},
		{MarketID: "usdx:usd", Price: sdk.OneDec()},
		{MarketID: "ust:usd", Price: sdk.OneDec()},
	}
	complete := append(prices, pricefeedtypes.CurrentPriceResponse{MarketID: "swp:usd", Price: sdk.OneDec()})
	allEligible := []uint64{1, 2, 3, 4, 5, 6, 7, 8, 9}
	cdc := app.MakeEncodingConfig().Marshaler
	bidder, err := sdk.AccAddressFromBech32("kava10eup8kvq26z8ekjj9rkplr2lwwynskftqc4ytv")
	require.NoError(t, err)
	// Forward bids pay the max bid. These reverse bids ask for half the current lot.
	wantAmounts := map[uint64]sdk.Coin{
		1: c("usdx", 10e6), 2: c("usdx", 10e6), 3: c("swp", 10e6),
		4: c("swp", 50e6), 5: c("ukava", 50e6), 6: c("swp", 50e6),
		7: c("ukava", 50e6), 8: c("ukava", 50e6), 9: c("ukava", 50e6),
	}
	for _, tc := range []struct {
		name      string
		auctions  []auctiontypes.Auction
		prices    pricefeedtypes.CurrentPriceResponses
		overrides string
		wantIDs   []uint64
	}{
		{"unused missing market", auctions[:1], prices, "", []uint64{1}},
		{"missing lot or bid", auctions, prices, "", []uint64{1, 8, 9}},
		{"no prices", auctions, nil, "", nil},
		{"known and unknown overrides", auctions, prices, `{"swp":"2","unknown":"2"}`, allEligible},
		{"price restored", auctions, complete, "", allEligible},
		{"override takes precedence", auctions, complete, `{"swp":"100"}`, []uint64{1, 2, 4, 6, 8, 9}},
		{"unusable override", auctions, complete, `{"swp":"0"}`, []uint64{1, 8, 9}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := configValues{kavaChainIdEnvKey: "test", kavaGrpcUrlEnvKey: "http://localhost:9090", profitMarginKey: "0.05"}
			if tc.overrides != "" {
				env[priceOverridesKey] = tc.overrides
			}
			config, err := LoadConfig(env)
			require.NoError(t, err)
			pages := &auctionPages{t: t, pages: map[string]*auctiontypes.QueryAuctionsResponse{
				"":       {Auctions: encodeAuctions(t, cdc, tc.auctions[:1]), Pagination: &query.PageResponse{NextKey: []byte("second")}},
				"second": {Auctions: encodeAuctions(t, cdc, tc.auctions[1:])},
			}}
			client := GrpcClient{cdc: cdc, Tm: blockFixture{}, Auction: pages, Pricefeed: priceFixture{prices: tc.prices},
				Cdp: cdpFixture{markets: cdpMarkets}, Hard: hardFixture{markets: hardMarkets}}
			data, err := GetAuctionData(client, config.PriceOverrides)
			require.NoError(t, err)
			require.Empty(t, pages.pages)
			require.Len(t, data.Auctions, len(tc.auctions))
			require.NotContains(t, data.Assets, "unknown")
			if swp, ok := data.Assets["swp"]; ok {
				require.Equal(t, sdk.NewInt(1e6), swp.ConversionFactor)
				require.Empty(t, data.UnpricedMarkets)
			} else {
				require.Equal(t, "swp:usd", data.UnpricedMarkets["swp"])
			}
			msgs := CreateBidMsgs(bidder, GetBids(zerolog.Nop(), data, bidder, config.ProfitMargin))
			require.Len(t, msgs, len(tc.wantIDs))
			for i, id := range tc.wantIDs {
				require.Equal(t, auctiontypes.NewMsgPlaceBid(id, bidder.String(), wantAmounts[id]), msgs[i])
			}
		})
	}
}

func TestPriceOverrideRequiresConversionFactor(t *testing.T) {
	markets := deduplicateMarkets(cdptypes.CollateralParams{
		{Denom: "badcdp", SpotMarketID: "swp:usd"},
	}, hardtypes.MoneyMarkets{
		{Denom: "swp", SpotMarketID: "swp:usd", ConversionFactor: sdk.ZeroInt()},
	})
	data := buildAuctionData(nil, markets, nil, map[string]sdk.Dec{"badcdp": sdk.OneDec(), "swp": sdk.OneDec()})
	require.Empty(t, data.Assets)
	require.Equal(t, map[string]string{"badcdp": "swp:usd", "swp": "swp:usd"}, data.UnpricedMarkets)
}

type blockFixture struct{ tmservice.ServiceClient }

func (blockFixture) GetLatestBlock(context.Context, *tmservice.GetLatestBlockRequest, ...grpc.CallOption) (*tmservice.GetLatestBlockResponse, error) {
	return &tmservice.GetLatestBlockResponse{Block: &tmproto.Block{Header: tmproto.Header{Height: 100}}}, nil
}

type priceFixture struct {
	pricefeedtypes.QueryClient
	prices pricefeedtypes.CurrentPriceResponses
	err    error
}

func (f priceFixture) Prices(context.Context, *pricefeedtypes.QueryPricesRequest, ...grpc.CallOption) (*pricefeedtypes.QueryPricesResponse, error) {
	return &pricefeedtypes.QueryPricesResponse{Prices: f.prices}, f.err
}

func TestAuctionPricefeedError(t *testing.T) {
	rpcErr := errors.New("pricefeed unavailable")
	client := GrpcClient{Tm: blockFixture{}, Pricefeed: priceFixture{err: rpcErr}}
	data, err := GetAuctionData(client, map[string]sdk.Dec{"swp": sdk.OneDec()})
	require.ErrorIs(t, err, rpcErr)
	require.Nil(t, data)
}

type configValues map[string]string

func (v configValues) Get(key string) string { return v[key] }

type cdpFixture struct {
	cdptypes.QueryClient
	markets cdptypes.CollateralParams
}

func (f cdpFixture) Params(context.Context, *cdptypes.QueryParamsRequest, ...grpc.CallOption) (*cdptypes.QueryParamsResponse, error) {
	return &cdptypes.QueryParamsResponse{Params: cdptypes.Params{CollateralParams: f.markets}}, nil
}

type hardFixture struct {
	hardtypes.QueryClient
	markets hardtypes.MoneyMarkets
}

func (f hardFixture) Params(context.Context, *hardtypes.QueryParamsRequest, ...grpc.CallOption) (*hardtypes.QueryParamsResponse, error) {
	return &hardtypes.QueryParamsResponse{Params: hardtypes.Params{MoneyMarkets: f.markets}}, nil
}

type auctionPages struct {
	auctiontypes.QueryClient
	t     *testing.T
	pages map[string]*auctiontypes.QueryAuctionsResponse
}

func (f *auctionPages) Auctions(ctx context.Context, req *auctiontypes.QueryAuctionsRequest, _ ...grpc.CallOption) (*auctiontypes.QueryAuctionsResponse, error) {
	f.t.Helper()
	md, _ := metadata.FromOutgoingContext(ctx)
	require.Equal(f.t, []string{"100"}, md.Get(grpctypes.GRPCBlockHeightHeader))
	require.EqualValues(f.t, PageLimit, req.Pagination.Limit)
	key := string(req.Pagination.Key)
	page, ok := f.pages[key]
	require.Truef(f.t, ok, "unexpected or repeated page key %q", key)
	delete(f.pages, key)
	return page, nil
}

func encodeAuctions(t *testing.T, cdc codec.Codec, auctions []auctiontypes.Auction) []*codectypes.Any {
	t.Helper()
	var packed []*codectypes.Any
	for _, auction := range auctions {
		wire, err := cdc.MarshalInterface(auction)
		require.NoError(t, err)
		var anyAuction codectypes.Any
		cdc.MustUnmarshal(wire, &anyAuction)
		packed = append(packed, &anyAuction)
	}
	return packed
}

type finalPageServer struct {
	auctiontypes.UnimplementedQueryServer
	response *auctiontypes.QueryAuctionsResponse
	served   atomic.Bool
}

func (s *finalPageServer) Auctions(context.Context, *auctiontypes.QueryAuctionsRequest) (*auctiontypes.QueryAuctionsResponse, error) {
	if s.served.Swap(true) {
		return nil, errors.New("requested another page after the final page")
	}
	return s.response, nil
}

func TestAllAuctionsFullFinalPage(t *testing.T) {
	cdc := app.MakeEncodingConfig().Marshaler
	auctions := make([]auctiontypes.Auction, PageLimit)
	for i := range auctions {
		auctions[i] = &auctiontypes.SurplusAuction{BaseAuction: auctiontypes.BaseAuction{ID: uint64(i + 1)}}
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	server := grpc.NewServer()
	auctiontypes.RegisterQueryServer(server, &finalPageServer{response: &auctiontypes.QueryAuctionsResponse{
		Auctions: encodeAuctions(t, cdc, auctions), Pagination: &query.PageResponse{},
	}})
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.Serve(listener) }()
	t.Cleanup(func() {
		server.Stop()
		require.NoError(t, <-serveErr)
	})
	client := NewGrpcClient("http://"+listener.Addr().String(), cdc)
	t.Cleanup(func() { require.NoError(t, client.GrpcClientConn.Close()) })
	ctx, cancel := context.WithTimeout(ctxAtHeight(100), 5*time.Second)
	defer cancel()
	got, err := client.AllAuctions(ctx)
	require.NoError(t, err)
	require.Len(t, got, PageLimit)
	for i := range got {
		require.Equal(t, auctions[i].GetID(), got[i].GetID())
	}
}

func TestAllAuctionsRejectsUndecodableAuction(t *testing.T) {
	cdc := app.MakeEncodingConfig().Marshaler
	for _, packed := range []*codectypes.Any{{}, {TypeUrl: "/unknown.Auction"}} {
		client := GrpcClient{cdc: cdc, Auction: &auctionPages{t: t, pages: map[string]*auctiontypes.QueryAuctionsResponse{
			"": {Auctions: []*codectypes.Any{packed}},
		}}}
		got, err := client.AllAuctions(ctxAtHeight(100))
		require.Error(t, err)
		require.Nil(t, got)
	}
}
