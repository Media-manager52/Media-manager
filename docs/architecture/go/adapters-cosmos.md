# Cosmos-containere og monteringer

[Alle pakker](README.md) · [Kildemappe](../../../internal/adapters/cosmos) · [Områder og test](../areas.md)

Pakken ligger i `internal/adapters/cosmos`.

Relevante områdetest omfatter `scripts/dev/check-area.sh settings`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [client.go](../../../internal/adapters/cosmos/client.go) | Forbinder til Cosmos-API'et | `New` |
| [find.go](../../../internal/adapters/cosmos/find.go) | Finder den relevante container | `FindContainer` |
| [mounts.go](../../../internal/adapters/cosmos/mounts.go) | Undersøger og ændrer containerens monteringer | `UnmarshalJSON` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [client_test.go](../../../internal/adapters/cosmos/client_test.go) | Test · Forbinder til Cosmos-API'et | `TestClientReadsContainersAndSendsMountsWithLimits` |
