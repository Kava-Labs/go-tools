# Kava Auction Bot

Automated bot for bidding on collateral and debt auctions on the Kava platform. Note - only compatible with v0.14+ of `kava`.

## Docker image

From the repository root, run `make -C auction-bot docker-build`. This builds the bot with the local `signing` module and loads the Linux amd64 image into local Docker as `auction-bot-service:<short-git-commit>`. To publish to ECR, use the existing `docker-login` and `docker-build-and-push` targets.

## Setup

Create a `.env` file:

```
# Chain id is the network id for the chain
KAVA_CHAIN_ID=kava_2222-10
# GRPC endpoint, scheme must be included
KAVA_GRPC_URL="https://grpc.testnet.kava.io:443"
# Mnemonic
KEEPER_MNEMONIC="secret words here"
# Profit margin required for bot to bid (1.5% in the example)
BID_MARGIN="0.015"
```

Optional config:

```
# Time between attempts to bid on auctions
BID_INTERVAL="10m"
# Manually set prices for assets
PRICE_OVERRIDES="{\"usdc\": \"1.00\",\"example\":\"1.234\"}"
```

Leave `PRICE_OVERRIDES` unset for normal deployment. The bot uses Kava's on-chain prices and skips auctions whose lot or bid asset lacks a usable price. It reevaluates them on the next poll. Setting an override supplies a fixed USD price per whole asset for that denom, even when an oracle quote is available. The override uses the market's on-chain conversion factor and takes precedence until you remove it and restart the bot. Auction alerts always use on-chain prices.

## Usage

```
go run .
```

Bot will bid attempt to bid on all auctions where the profit margin is greater than what is specified in `BID_MARGIN`. Note, bot does not currently track account balances, so it will attempt to create bids even for auctions for which it doesn't have sufficient funds.
