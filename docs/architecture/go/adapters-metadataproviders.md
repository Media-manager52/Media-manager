# Eksterne kilder til metadata

[Alle pakker](README.md) · [Kildemappe](../../../internal/adapters/metadataproviders) · [Områder og test](../areas.md)

Pakken ligger i `internal/adapters/metadataproviders`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [doc.go](../../../internal/adapters/metadataproviders/doc.go) | Pakkens ansvar og grænser · Eksterne kilder til metadata | — |
| [plex_discovery.go](../../../internal/adapters/metadataproviders/plex_discovery.go) | Finder forslag gennem Plex | `MetadataSourceLabel` |
| [plex_items.go](../../../internal/adapters/metadataproviders/plex_items.go) | Omsætter Plex-elementer til katalogdata | `item` |
| [plex_metadata.go](../../../internal/adapters/metadataproviders/plex_metadata.go) | Slår metadata op hos Plex | `Metadata` |
| [plex_search.go](../../../internal/adapters/metadataproviders/plex_search.go) | Søger i Plex | `Search` |
| [plex_transport.go](../../../internal/adapters/metadataproviders/plex_transport.go) | Sender Plex-kald til metadataopslag | `token` |
| [provider.go](../../../internal/adapters/metadataproviders/provider.go) | Definerer fælles grænseflade til metadataudbydere | `UnmarshalJSON` |
| [simkl.go](../../../internal/adapters/metadataproviders/simkl.go) | Henter metadata fra SIMKL | `NewSimkl` |
| [tmdb.go](../../../internal/adapters/metadataproviders/tmdb.go) | Henter film- og seriedata fra TMDB | `NewTMDB` |
| [tmdb_discovery.go](../../../internal/adapters/metadataproviders/tmdb_discovery.go) | Finder forslag gennem TMDB | `Check` |
| [tmdb_source.go](../../../internal/adapters/metadataproviders/tmdb_source.go) | Kobler TMDB til metadatakilden | `Invalidate` |
| [tvdb.go](../../../internal/adapters/metadataproviders/tvdb.go) | Slår metadata op hos TVDB | `NewTVDB` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [plex_discovery_test.go](../../../internal/adapters/metadataproviders/plex_discovery_test.go) | Test · Finder forslag gennem Plex | `TestPlexSearchReturnsTMDBKeyedTitlesWithoutPlexYears` |
| [provider_test.go](../../../internal/adapters/metadataproviders/provider_test.go) | Test · Definerer fælles grænseflade til metadataudbydere | `TestTMDBLookupUsesExactIdentityAndRichBoundedDetail` |
| [tmdb_discovery_test.go](../../../internal/adapters/metadataproviders/tmdb_discovery_test.go) | Test · Finder forslag gennem TMDB | `TestTMDBDiscoveryAnswersLikeSeerr` |
