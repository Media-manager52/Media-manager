# Agentværktøjer via ejerens API

[Alle pakker](README.md) · [Kildemappe](../../../internal/mcpserver) · [Områder og test](../areas.md)

Pakken ligger i `internal/mcpserver`.

## Program og pakkebeskrivelse

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [http_client.go](../../../internal/mcpserver/http_client.go) | Sender MCP-værktøjers kald til ejerens HTTP-API | `call` |
| [operations.go](../../../internal/mcpserver/operations.go) | Indlæser operationer og tilhørende API-skemaer | `operation` |
| [overview.go](../../../internal/mcpserver/overview.go) | Samler et kompakt overblik til agenten | `overview` |
| [server.go](../../../internal/mcpserver/server.go) | Styrer MCP-protokol og forespørgsler | `Run` |
| [tools.go](../../../internal/mcpserver/tools.go) | Definerer værktøjer og validerer argumenter | `toolDefinitions` |

## Test og testhjælp

| Fil | Ansvar | Én indgang i filen |
| --- | --- | --- |
| [server_test.go](../../../internal/mcpserver/server_test.go) | Test · Styrer MCP-protokol og forespørgsler | `TestMCPHandshakeToolsAndProtocolErrors` |
