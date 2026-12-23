# Newznab-søgning, NFO og NZB

[Alle pakker](README.md) · [Kildemappe](../../../internal/adapters/newznab) · [Områder og test](../areas.md)

Pakken ligger i `internal/adapters/newznab`.

Relevante områdetest omfatter `scripts/dev/check-area.sh commissioning`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [capabilities.go](../../../internal/adapters/newznab/capabilities.go) | Beskriver udbyderens søgemuligheder | `SelectSearchDialects` |
| [caps_parser.go](../../../internal/adapters/newznab/caps_parser.go) | Fortolker udbyderens CAPS-svar | `ParseCaps` |
| [client.go](../../../internal/adapters/newznab/client.go) | Opretter klient og styrer Newznab-kald | `Error` |
| [doc.go](../../../internal/adapters/newznab/doc.go) | Pakkens ansvar og grænser · Newznab-søgning, NFO og NZB | — |
| [feed_streams.go](../../../internal/adapters/newznab/feed_streams.go) | Bestemmer tilgængelige feeds | `FeedStreams` |
| [media.go](../../../internal/adapters/newznab/media.go) | Fortolker medieoplysninger i Newznab-data | `MediaInfoFields` |
| [nfo.go](../../../internal/adapters/newznab/nfo.go) | Definerer sprogdata og mønstre til fortolkning af NFO | `NFOLanguages` |
| [nfo_endpoint.go](../../../internal/adapters/newznab/nfo_endpoint.go) | Vælger adresse til NFO-opslag | `MissingRequired` |
| [nfo_inspect.go](../../../internal/adapters/newznab/nfo_inspect.go) | Undersøger NFO-indhold for tekniske data | `AdvertisedNFOFunction` |
| [nfo_languages.go](../../../internal/adapters/newznab/nfo_languages.go) | Genkender sprog i NFO | `ParseNFOLanguages` |
| [nfo_text.go](../../../internal/adapters/newznab/nfo_text.go) | Bearbejder NFO-tekst | `nfoText` |
| [nzb.go](../../../internal/adapters/newznab/nzb.go) | Henter NZB under adgangskontrol og beregner pakkens identitet | `GetNZBPackageFromLocatorGuarded` |
| [package_files.go](../../../internal/adapters/newznab/package_files.go) | Udleder pakkens filoversigt | `PackageFiles` |
| [parser.go](../../../internal/adapters/newznab/parser.go) | Fortolker svar fra udbyderen | `UnmarshalXML` |
| [provider_contract.go](../../../internal/adapters/newznab/provider_contract.go) | Tilpasser forespørgsler til udbyderens kontrakt | `SearchMode` |
| [provider_limits.go](../../../internal/adapters/newznab/provider_limits.go) | Fortolker udbyderens kvoter | `ParseProviderLimits` |
| [redirect.go](../../../internal/adapters/newznab/redirect.go) | Kontrollerer omdirigeringer | `rejectAutomaticRedirect` |
| [request.go](../../../internal/adapters/newznab/request.go) | Bygger HTTP-forespørgsler | `request` |
| [response.go](../../../internal/adapters/newznab/response.go) | Behandler HTTP-svar og fejl | `validationFailureOutcome` |
| [retrieval.go](../../../internal/adapters/newznab/retrieval.go) | Henter udgivelsen fra udbyderen | `DownloadLocatorReference` |
| [sanitize.go](../../../internal/adapters/newznab/sanitize.go) | Fjerner følsomme værdier fra udbyderdata | `SanitizeObservation` |
| [search_date.go](../../../internal/adapters/newznab/search_date.go) | Fortolker søgeresultaters datoer | `parseUsenetDate` |
| [search_item.go](../../../internal/adapters/newznab/search_item.go) | Omsætter ét søgeresultat | `text` |
| [search_page.go](../../../internal/adapters/newznab/search_page.go) | Samler søgeresultater på en side | `ParseSearch` |
| [search_requests.go](../../../internal/adapters/newznab/search_requests.go) | Bygger udbyderspecifikke søgekald | `BrowseSearch` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [capabilities_test.go](../../../internal/adapters/newznab/capabilities_test.go) | Test · Beskriver udbyderens søgemuligheder | `TestSelectSearchDialectsPrefersAdvertisedSpecializedModes` |
| [client_hardening_test.go](../../../internal/adapters/newznab/client_hardening_test.go) | Test af beskyttelse af klientkald | `TestClientReadsProviderLimitFieldsFromAnswer` |
| [client_test.go](../../../internal/adapters/newznab/client_test.go) | Test · Opretter klient og styrer Newznab-kald | `TestSearchEncodesExactXMLWireRequest` |
| [filler_id_test.go](../../../internal/adapters/newznab/filler_id_test.go) | Test af tomme numre fra udbyderen | `TestNormalizeFactsDropsFillerIDs` |
| [media_test.go](../../../internal/adapters/newznab/media_test.go) | Test · Fortolker medieoplysninger i Newznab-data | `TestProviderMediaFieldsAndNFO` |
| [nfo_test.go](../../../internal/adapters/newznab/nfo_test.go) | Test · Definerer sprogdata og mønstre til fortolkning af NFO | `TestParseNFOLanguages` |
| [nfo_unsupported_test.go](../../../internal/adapters/newznab/nfo_unsupported_test.go) | Test af udbydere uden NFO | `TestTreasureMapsNFOIsSkippedWithoutRequestsOrBudgetButNZBStillWorks` |
| [package_files_test.go](../../../internal/adapters/newznab/package_files_test.go) | Test · Udleder pakkens filoversigt | `TestPackageFilesExtractsFileSubjects` |
| [parser_test.go](../../../internal/adapters/newznab/parser_test.go) | Test · Fortolker svar fra udbyderen | `TestParsersRejectUnrelatedXML` |
| [provider_contract_test.go](../../../internal/adapters/newznab/provider_contract_test.go) | Test · Tilpasser forespørgsler til udbyderens kontrakt | `TestProviderContractRegistryRequiresExactCanonicalKeys` |
| [provider_limits_test.go](../../../internal/adapters/newznab/provider_limits_test.go) | Test · Fortolker udbyderens kvoter | `TestParseProviderLimitsReadsTheStatedCounters` |
| [redirect_security_test.go](../../../internal/adapters/newznab/redirect_security_test.go) | Test af sikkerhed ved omdirigering | `TestGoAutomaticRedirectsAreDisabled` |
| [sanitize_test.go](../../../internal/adapters/newznab/sanitize_test.go) | Test · Fjerner følsomme værdier fra udbyderdata | `TestSanitizeProviderValueRemovesCredentialQueriesAndPreservesMetadata` |
| [treasure_maps_download_test.go](../../../internal/adapters/newznab/treasure_maps_download_test.go) | Test af hentning fra Treasure Maps | `TestTreasureMapsReleaseIDDownloadContract` |
