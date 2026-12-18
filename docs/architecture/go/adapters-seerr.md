# Seerr-ønsker og webhooks

[Alle pakker](README.md) · [Kildemappe](../../../internal/adapters/seerr) · [Områder og test](../areas.md)

Pakken ligger i `internal/adapters/seerr`.

Relevante områdetest omfatter `scripts/dev/check-area.sh seerr`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [client.go](../../../internal/adapters/seerr/client.go) | Opretter klient og udfører Seerr-kald | `Config` |
| [doc.go](../../../internal/adapters/seerr/doc.go) | Pakkens ansvar og grænser · Seerr-ønsker og webhooks | — |
| [media_status.go](../../../internal/adapters/seerr/media_status.go) | Slår mediets status op | `SetMediaStatus` |
| [metadata.go](../../../internal/adapters/seerr/metadata.go) | Henter metadata fra Seerr | `Search` |
| [requests.go](../../../internal/adapters/seerr/requests.go) | Henter og behandler ønsker | `New` |
| [webhook.go](../../../internal/adapters/seerr/webhook.go) | Håndterer webhooks fra Seerr | `AuthenticateWebhook` |
| [webhook_settings.go](../../../internal/adapters/seerr/webhook_settings.go) | Konfigurerer webhook i Seerr | `WebhookSettings` |
| [webhook_types.go](../../../internal/adapters/seerr/webhook_types.go) | Definerer webhookens felter | `UnmarshalJSON` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [client_test.go](../../../internal/adapters/seerr/client_test.go) | Test · Opretter klient og udfører Seerr-kald | `TestSetMediaStatusUsesSupportedBoundedEndpoint` |
