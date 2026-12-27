package upgrade

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
)

func expectedRollbackIdentity(record TaskRecord) (RuntimeIdentity, error) {
	if record.Preflight == nil {
		return RuntimeIdentity{}, errors.New("rollback requires original installation preflight")
	}
	if !validDigest(record.Preflight.MigrationDigest) || NormalizeDatabaseDialect(record.Preflight.DatabaseDialect) == "" {
		return RuntimeIdentity{}, errors.New("rollback requires original database identity")
	}
	expected := RuntimeIdentity{Version: record.Preflight.CurrentVersion, BuildID: record.Preflight.CurrentBuildID, TaskID: record.TaskID, DatabaseReady: true, DatabaseDialect: record.Preflight.DatabaseDialect, MigrationDigest: record.Preflight.MigrationDigest}
	if record.Preflight.DatabaseDialect != "sqlite" && !failedBeforeMigration(record) {
		if !record.Compatibility.AllowsAutomaticRollback() || !validDigest(record.Compatibility.Database.TargetMigrationDigest) {
			return RuntimeIdentity{}, errors.New("rollback requires signed compatibility with the migrated external database")
		}
		// External databases are never restored automatically. The previous
		// binary must validate the migrated state declared by the signer.
		expected.MigrationDigest = record.Compatibility.Database.TargetMigrationDigest
	}
	if err := validateExpectedRuntimeIdentity(expected); err != nil {
		return RuntimeIdentity{}, fmt.Errorf("rollback source identity: %w", err)
	}
	return expected, nil
}

func validateRollbackRuntime(ctx context.Context, layout RegisteredLayout, record TaskRecord, probe RuntimeIdentityProbe) error {
	expected, err := expectedRollbackIdentity(record)
	if err != nil {
		return err
	}
	probe.URL = layout.ReadinessURL
	return probe.Validate(ctx, expected)
}

// restoreRollbackDatabase is called only after all candidate writers have
// stopped, and before the old process starts. External databases are never
// overwritten automatically: only an explicit signed old-binary-compatible
// contract can authorize trying the old process against the migrated schema.
func restoreRollbackDatabase(ctx context.Context, layout RegisteredLayout, record TaskRecord) error {
	if record.Committed {
		return errors.New("committed task cannot restore a prior database snapshot")
	}
	if record.Preflight == nil {
		return errors.New("rollback requires database source evidence")
	}
	if failedBeforeMigration(record) {
		// No migration boundary has been entered yet.
		return nil
	}
	if record.Preflight.DatabaseDialect != "sqlite" {
		if !record.Compatibility.AllowsAutomaticRollback() {
			return errors.New("external database rollback lacks signed old-binary compatibility")
		}
		return nil
	}
	database, err := registeredSQLiteDatabase(layout, record)
	if err != nil {
		return err
	}
	if database == "" {
		return errors.New("registered SQLite restore destination is unavailable")
	}
	backupRoot := filepath.Join(layout.State, "backups", record.TaskID)
	complete, err := validateBackupComplete(backupRoot, database)
	if err != nil {
		return err
	}
	if !complete {
		return errors.New("SQLite rollback snapshot is incomplete")
	}
	return SQLiteRestore(ctx, filepath.Join(backupRoot, "database.sqlite"), database)
}

func failedBeforeMigration(record TaskRecord) bool {
	phase := record.Phase
	if phase == PhaseFailed || phase == PhaseRecoveryRequired {
		phase = record.FailurePhase
	}
	return phase == PhaseStopping || phase == PhaseBackingUp
}

// PhaseStopping is entered *before* the capacity check. Only a recovery task
// still owning the maintenance gate may interrupt a service. Plain failed
// records (including legacy "failed / stopping") never authorize a rollback.
func CanRequestRollback(record TaskRecord) bool {
	if record.Committed || record.Phase != PhaseRecoveryRequired {
		return false
	}
	switch record.FailurePhase {
	case PhaseStopping, PhaseBackingUp, PhaseMigrating, PhaseActivating, PhaseValidating:
		return true
	}
	return false
}

var errRollbackAdmission = errors.New("task is not eligible for rollback")

// The task index is append-only in creation order. Never sort it by UpdatedAt
// here: reporting a diagnostic for an old task can change that timestamp.
func rollbackCandidate(store *TaskStore, gate *GateStore, id string) (TaskRecord, error) {
	records, err := store.List()
	if err != nil {
		return TaskRecord{}, err
	}
	if len(records) == 0 || records[len(records)-1].TaskID != id {
		return TaskRecord{}, fmt.Errorf("%w: a newer task exists or the task is missing", errRollbackAdmission)
	}
	record := records[len(records)-1]
	if record.Committed {
		return TaskRecord{}, errors.New("committed task requires a new compatibility review before rollback")
	}
	if !CanRequestRollback(record) {
		return TaskRecord{}, fmt.Errorf("%w: no unresolved service switch", errRollbackAdmission)
	}
	if gate != nil {
		state, err := gate.Load()
		if err != nil {
			return TaskRecord{}, err
		}
		// A retry may find the previous candidate gate after the helper was
		// interrupted during an operator recovery.
		recovery := state.Mode == GateRecovery && (state.BuildID == "" || state.BuildID == record.BuildID)
		interrupted := state.Mode == GateCandidate && state.Reason == rollbackGateReason && record.Preflight != nil && state.BuildID == record.Preflight.CurrentBuildID
		if state.TaskID != id || (!recovery && !interrupted) {
			return TaskRecord{}, fmt.Errorf("%w: maintenance gate does not match this recovery", errRollbackAdmission)
		}
	}
	return record, nil
}

const rollbackGateReason = "validating previous release"

type rollbackTargetChecker interface{ CheckRollbackTarget(TaskRecord) error }

func checkRecoveryIdentity(dir, version, build string) error {
	got, err := readInstalledIdentity(dir)
	if err != nil {
		return err
	}
	if got.Version != version || got.BuildID != build {
		return errors.New("release version or build no longer matches the recovery task")
	}
	return nil
}

func (s *UnixServer) eligibleRecovery(id string) (TaskRecord, error) {
	record, err := rollbackCandidate(s.Store, s.Gate, id)
	if err != nil {
		return TaskRecord{}, err
	}
	if guard, ok := s.Executor.(rollbackTargetChecker); ok {
		if err := guard.CheckRollbackTarget(record); err != nil {
			return TaskRecord{}, err
		}
	}
	return record, nil
}
