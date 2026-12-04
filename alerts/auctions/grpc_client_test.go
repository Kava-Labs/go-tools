package auctions

import (
	"context"
	"log"
	"os"
	"testing"

	codectypes "github.com/cosmos/cosmos-sdk/codec/types"
	grpctypes "github.com/cosmos/cosmos-sdk/types/grpc"
	"github.com/cosmos/cosmos-sdk/types/query"
	kava "github.com/kava-labs/kava/app"
	kavagrpc "github.com/kava-labs/kava/client/grpc"
	kavaquery "github.com/kava-labs/kava/client/grpc/query"
	auctiontypes "github.com/kava-labs/kava/x/auction/types"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"

	"github.com/stretchr/testify/require"
)

// pruning node stores only latest data and doesn't store historical data.
// It is much more performant and can be used for transaction search, as on archive node it is very slow.
var pruningQueryClient AuctionClient

// we should use dataQueryClient only for historical data, as pruning node doesn't contain historical data
var dataQueryClient AuctionClient

func TestMain(m *testing.M) {
	kava.SetSDKConfig()

	// Create codec for messages
	encodingConfig := kava.MakeEncodingConfig()

	pruningGRPCClient, err := kavagrpc.NewClient("https://grpc.kava.io:443")
	if err != nil {
		log.Fatalf("grpc client failed to connect %s", err)
	}

	dataGRPCClient, err := kavagrpc.NewClient("https://grpc.data.infra.kava.io:443")
	if err != nil {
		log.Fatalf("grpc client failed to connect %s", err)
	}

	pruningQueryClient = NewGrpcAuctionClient(pruningGRPCClient, encodingConfig.Marshaler)
	dataQueryClient = NewGrpcAuctionClient(dataGRPCClient, encodingConfig.Marshaler)

	os.Exit(m.Run())
}

func TestGrpcGetInfo(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode")
	}

	info, err := pruningQueryClient.GetInfo()
	require.NoError(t, err)
	require.Greater(t, info.LatestHeight, int64(11000000))
	require.Equal(t, "kava_2222-10", info.ChainId)
}

func TestGrpcGetPrices(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode")
	}

	prices, err := dataQueryClient.GetPrices(11000000)
	require.NoError(t, err)
	require.Len(t, prices, 29)
	for _, price := range prices {
		require.NotEmpty(t, price.MarketID)
		require.NotEmpty(t, price.Price)
	}
}

func TestGrpcGetAuctions(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode")
	}

	auctions, err := dataQueryClient.GetAuctions(11000000)
	require.NoError(t, err)
	require.Len(t, auctions, 10)
	for _, auction := range auctions {
		require.NotEmpty(t, auction.GetID())
		require.NotEmpty(t, auction.GetInitiator())
		require.NotEmpty(t, auction.GetLot())
		require.NotEmpty(t, auction.GetBid())
		require.NotEmpty(t, auction.GetEndTime())
	}
}

type auctionPageFixture struct {
	auctiontypes.QueryClient
	t     *testing.T
	pages map[string]*auctiontypes.QueryAuctionsResponse
}

func (f *auctionPageFixture) Auctions(ctx context.Context, req *auctiontypes.QueryAuctionsRequest, _ ...grpc.CallOption) (*auctiontypes.QueryAuctionsResponse, error) {
	f.t.Helper()
	md, _ := metadata.FromOutgoingContext(ctx)
	require.Equal(f.t, []string{"123"}, md.Get(grpctypes.GRPCBlockHeightHeader))
	key := string(req.Pagination.Key)
	page, ok := f.pages[key]
	require.Truef(f.t, ok, "unexpected or repeated page key %q", key)
	delete(f.pages, key)
	return page, nil
}

func TestGrpcAuctionPages(t *testing.T) {
	cdc := kava.MakeEncodingConfig().Marshaler
	pack := func(auction auctiontypes.Auction) *codectypes.Any {
		wire, err := cdc.MarshalInterface(auction)
		require.NoError(t, err)
		var packed codectypes.Any
		cdc.MustUnmarshal(wire, &packed)
		return &packed
	}
	first := pack(&auctiontypes.CollateralAuction{BaseAuction: auctiontypes.BaseAuction{ID: 11}})
	last := pack(&auctiontypes.DebtAuction{BaseAuction: auctiontypes.BaseAuction{ID: 12}})
	for _, tc := range []struct {
		name  string
		last  *codectypes.Any
		valid bool
	}{
		{"registered auction", last, true},
		{"missing type", &codectypes.Any{}, false},
		{"unknown type", &codectypes.Any{TypeUrl: "/unknown.Auction"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pages := &auctionPageFixture{t: t, pages: map[string]*auctiontypes.QueryAuctionsResponse{
				"":       {Auctions: []*codectypes.Any{first}, Pagination: &query.PageResponse{NextKey: []byte("second")}},
				"second": {Auctions: []*codectypes.Any{tc.last}, Pagination: &query.PageResponse{NextKey: []byte{}}},
			}}
			client := NewGrpcAuctionClient(&kavagrpc.KavaGrpcClient{Query: &kavaquery.QueryClient{Auction: pages}}, cdc)
			got, err := client.GetAuctions(123)
			require.Empty(t, pages.pages)
			if !tc.valid {
				require.Error(t, err)
				require.Nil(t, got)
				return
			}
			require.NoError(t, err)
			require.Len(t, got, 2)
			require.IsType(t, &auctiontypes.CollateralAuction{}, got[0])
			require.EqualValues(t, 11, got[0].GetID())
			require.IsType(t, &auctiontypes.DebtAuction{}, got[1])
			require.EqualValues(t, 12, got[1].GetID())
		})
	}
}

func TestGrpcGetMarkets(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode")
	}

	markets, err := dataQueryClient.GetCollateralParams(11000000)
	require.NoError(t, err)
	require.Len(t, markets, 10)
}

func TestGrpcGetMoneyMarkets(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping test in short mode")
	}

	moneyMarkets, err := dataQueryClient.GetMoneyMarkets(11000000)
	require.NoError(t, err)
	require.Len(t, moneyMarkets, 16)
}
