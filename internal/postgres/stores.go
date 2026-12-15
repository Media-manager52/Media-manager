package postgres

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/media-manager/media-manager/internal/postgres/accountstore"
	"github.com/media-manager/media-manager/internal/postgres/backupstore"
	"github.com/media-manager/media-manager/internal/postgres/commissioningstore"
	"github.com/media-manager/media-manager/internal/postgres/errorlogstore"
	"github.com/media-manager/media-manager/internal/postgres/importliststore"
	"github.com/media-manager/media-manager/internal/postgres/noticestore"
	"github.com/media-manager/media-manager/internal/postgres/notificationstore"
	"github.com/media-manager/media-manager/internal/postgres/servarrstore"
	"github.com/media-manager/media-manager/internal/postgres/streamingstore"
)

// Store is the one storage entry point callers use. Subjects that stand on
// their own live in their own package under internal/postgres and are embedded
// here, so their methods stay on Store and callers do not change. The aliases
// below keep the subject types available as postgres.X for the same reason.
type Store struct {
	Pool              *pgxpool.Pool
	acquisitionLimits AcquisitionLimits
	// relocateCheckpoint lets tests interrupt a move at every boundary.
	relocateCheckpoint func() error

	backupstore.Backups
	accountstore.Accounts
	streamingstore.Streaming
	notificationstore.Notifications
	noticestore.Notices
	importliststore.ImportLists
	servarrstore.ServarrViews
	errorlogstore.ErrorLogs
	commissioningstore.Commissioning
}

func newStore(pool *pgxpool.Pool) *Store {
	return &Store{
		Pool:          pool,
		Backups:       backupstore.Backups{Pool: pool},
		Accounts:      accountstore.Accounts{Pool: pool},
		Streaming:     streamingstore.Streaming{Pool: pool},
		Notifications: notificationstore.Notifications{Pool: pool},
		Notices:       noticestore.Notices{Pool: pool},
		ImportLists:   importliststore.ImportLists{Pool: pool},
		ServarrViews:  servarrstore.ServarrViews{Pool: pool},
		ErrorLogs:     errorlogstore.ErrorLogs{Pool: pool},
		Commissioning: commissioningstore.Commissioning{Pool: pool},
	}
}

type BackupRecord = backupstore.BackupRecord

type StreamingViewerRecord = accountstore.StreamingViewerRecord
type StreamingAddonSettings = accountstore.StreamingAddonSettings
type PlaybackHistoryRecord = streamingstore.PlaybackHistoryRecord
type ReleaseHealthRecord = streamingstore.ReleaseHealthRecord
type MeasurementInsights = streamingstore.MeasurementInsights
type IndexerInsight = streamingstore.IndexerInsight
type NameHintInsight = streamingstore.NameHintInsight
type ReleaseGroupInsight = streamingstore.ReleaseGroupInsight
type ViewerSharingAlert = streamingstore.ViewerSharingAlert

var (
	ErrStreamingViewerExists   = accountstore.ErrViewerExists
	ErrStreamingViewerNotFound = accountstore.ErrViewerNotFound
	ErrStreamingViewerInvalid  = accountstore.ErrViewerInvalid
)

var ErrBackupInProgress = backupstore.ErrBackupInProgress
var ErrBackupNotDue = backupstore.ErrBackupNotDue

type NotificationDelivery = notificationstore.NotificationDelivery
type NotificationDeliveryContext = notificationstore.NotificationDeliveryContext
type NotificationDestination = notificationstore.NotificationDestination

type IndexerFailure = noticestore.IndexerFailure

var RedactNotificationEndpoint = notificationstore.RedactNotificationEndpoint

type ImportList = importliststore.ImportList
type ImportListItem = importliststore.ImportListItem
type ImportListSnapshot = importliststore.ImportListSnapshot
type ImportListEntry = importliststore.ImportListEntry
type ImportListCounts = importliststore.ImportListCounts
type ImportListSeen = importliststore.ImportListSeen
type MDBListSettings = importliststore.MDBListSettings

const MDBListSyncInterval = importliststore.MDBListSyncInterval

var ErrDuplicateSnapshot = importliststore.ErrDuplicateSnapshot

type ServarrMovie = servarrstore.ServarrMovie
type ServarrSeries = servarrstore.ServarrSeries
type ServarrSeriesSeason = servarrstore.ServarrSeriesSeason

const ErrorLogWindow = errorlogstore.ErrorLogWindow

type ErrorLog = errorlogstore.ErrorLog
type ErrorLogEntry = errorlogstore.ErrorLogEntry
type ErrorLogFilter = errorlogstore.ErrorLogFilter

const commissionedScopedIndexerSQL = commissioningstore.CommissionedScopedIndexerSQL

const MaxOldBoysGrabLimit = commissioningstore.MaxOldBoysGrabLimit
const MaxOldBoysQueryLimit = commissioningstore.MaxOldBoysQueryLimit

type IndexerSettingsPatch = commissioningstore.IndexerSettingsPatch

var ErrInvalidOldBoysBudget = commissioningstore.ErrInvalidOldBoysBudget
var OldBoysMediaAllowed = commissioningstore.OldBoysMediaAllowed
var ReservationLockKeyForTest = commissioningstore.ReservationLockKeyForTest
