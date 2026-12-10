package newznab

import (
	"regexp"

	"github.com/media-manager/media-manager/internal/indexers"
)

// maxCAPSParameterNames bounds the advertised parameter names kept per mode.
const maxCAPSParameterNames = 256

var advertisedParameterNamePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9._-]{0,63}$`)

type SearchMode = indexers.SearchMode

const (
	SearchModeGeneral = indexers.SearchModeGeneral
	SearchModeMovie   = indexers.SearchModeMovie
	SearchModeTV      = indexers.SearchModeTV
)

type WireParameter = indexers.WireParameter

const (
	WireQuery    = indexers.WireQuery
	WireIMDbID   = indexers.WireIMDbID
	WireTMDbID   = indexers.WireTMDbID
	WireTVDbID   = indexers.WireTVDbID
	WireTVMazeID = indexers.WireTVMazeID
	WireYear     = indexers.WireYear
	WireSeason   = indexers.WireSeason
	WireEpisode  = indexers.WireEpisode
	WireExtended = indexers.WireExtended
)

type CAPSElementState = indexers.CAPSElementState

const (
	CAPSElementAbsent                 = indexers.CAPSElementAbsent
	CAPSElementPresentAvailable       = indexers.CAPSElementPresentAvailable
	CAPSElementPresentUnavailable     = indexers.CAPSElementPresentUnavailable
	CAPSElementPresentUninterpretable = indexers.CAPSElementPresentUninterpretable
)

type CAPSModeObservation = indexers.CAPSModeObservation
type ProviderContractRef = indexers.ProviderContractRef

const (
	ProviderContractNZBFinderV1    = indexers.ProviderContractNZBFinderV1
	ProviderContractPath32GetNZBV1 = indexers.ProviderContractPath32GetNZBV1
	ProviderContractDrunkenSlugV1  = indexers.ProviderContractDrunkenSlugV1
)
