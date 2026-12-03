package mariadb

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Kaese72/device-store/ingestmodels"
	"github.com/Kaese72/device-store/internal/config"
	"github.com/Kaese72/device-store/internal/logging"
	"github.com/Kaese72/device-store/internal/persistence/intermediaries"
	"github.com/Kaese72/device-store/restmodels"
	// aliased: this file uses a local "query" variable for the SQL string
	// being built in nearly every function, which would otherwise shadow
	// the package.
	libquery "github.com/Kaese72/huemie-lib/query"
	"github.com/Kaese72/huemie-lib/telemetry"
	"github.com/danielgtaylor/huma/v2"
)

type mariadbPersistence struct {
	db *sql.DB
}

func NewMariadbPersistence(conf config.DatabaseConfig) (mariadbPersistence, error) {
	db, err := telemetry.OpenDB("mysql", fmt.Sprintf("%s:%s@tcp(%s:%d)/%s?parseTime=true&loc=UTC", conf.User, conf.Password, conf.Host, conf.Port, conf.Database))
	if err != nil {
		logging.Fatal(err.Error(), context.Background())
		return mariadbPersistence{}, err
	}
	return mariadbPersistence{
		db: db,
	}, nil
}

// Ping checks that MariaDB is reachable, for the readiness probe.
func (persistence mariadbPersistence) Ping(ctx context.Context) error {
	return persistence.db.PingContext(ctx)
}

// deviceIdEqualsOperator validates that the value is a plain integer before
// building an "id = ?" fragment, since the devices.id column expects one
// (query.EqualsOperator doesn't validate the value's shape at all).
func deviceIdEqualsOperator(column string) map[string]libquery.OperatorFunc {
	return map[string]libquery.OperatorFunc{
		"eq": func(value string) (string, []any, error) {
			if !regexp.MustCompile(`^\d+$`).MatchString(value) {
				return "", nil, huma.Error400BadRequest(fmt.Sprintf("%s filter must be an integer value", column))
			}
			return column + " = ?", []any{value}, nil
		},
	}
}

// integerInOperator wraps query.InOperator's "in" operator with an
// integer-shape check on every comma-separated value.
func integerInOperator(column string) map[string]libquery.OperatorFunc {
	in := libquery.InOperator(column)["in"]
	return map[string]libquery.OperatorFunc{
		"in": func(value string) (string, []any, error) {
			for _, rawValue := range strings.Split(value, ",") {
				if !regexp.MustCompile(`^\d+$`).MatchString(strings.TrimSpace(rawValue)) {
					return "", nil, huma.Error400BadRequest(fmt.Sprintf("%s filter must be a comma-separated list of integer values", column))
				}
			}
			return in(value)
		},
	}
}

// deviceFilters defines what filters are available for the devices model
var deviceFilters = map[string]libquery.FieldSpec{
	"bridge-identifier": libquery.Merge(libquery.EqualsOperator("bridgeIdentifier")),
	"id":                libquery.Merge(deviceIdEqualsOperator("id"), integerInOperator("id")),
	"name":              libquery.Merge(libquery.TextOperators("name")),
}

// validateTimestamp validates that the valis is on the format 'YYYY-MM-DD' or 'YYYY-MM-DD HH:MM:SS'
func validateTimestamp(value string) error {
	if regexp.MustCompile(`^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$`).MatchString(value) {
		_, err := time.Parse("2006-01-02 15:04:05", value)
		if err == nil {
			return nil
		}
		return huma.Error400BadRequest(fmt.Sprintf("timestamp parsing error %s", err.Error()))
	}
	if regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`).MatchString(value) {
		_, err := time.Parse("2006-01-02", value)
		if err == nil {
			return nil
		}
		return huma.Error400BadRequest(fmt.Sprintf("timestamp parsing error %s", err.Error()))
	}
	return huma.Error400BadRequest("timestamp filter must be on the format 'YYYY-MM-DD' or 'YYYY-MM-DD HH:MM:SS'")
}

// deviceAttributeAuditFilters defines what filters are available for the deviceAttributeAudit model
var deviceAttributeAuditFilters = map[string]libquery.FieldSpec{
	"deviceId": libquery.Merge(deviceIdEqualsOperator("deviceId")),
	"name":     libquery.Merge(libquery.EqualsOperator("name")),
	"timestamp": {
		Operators: map[string]libquery.OperatorFunc{
			"eq": func(value string) (string, []any, error) {
				return "timestamp = ?", []any{value}, validateTimestamp(value)
			},
			"gt": func(value string) (string, []any, error) {
				return "timestamp > ?", []any{value}, validateTimestamp(value)
			},
			"lt": func(value string) (string, []any, error) {
				return "timestamp < ?", []any{value}, validateTimestamp(value)
			},
		},
	},
	// We intentionally leave out old and new values for now
}

type GetDevicesCapabilityIntermediate struct {
	Name          string    `json:"name"`
	Updated       time.Time `json:"updated"`
	ArgumentSpecs []struct {
		Name    string `json:"name"`
		Boolean *struct {
			Default *bool `json:"default,omitempty"`
		} `json:"boolean,omitempty"`
		Numeric *struct {
			Min     float32  `json:"min"`
			Max     float32  `json:"max"`
			Default *float32 `json:"default,omitempty"`
		} `json:"numeric,omitempty"`
		Text *struct {
			Default *string `json:"default,omitempty"`
			Min     *int    `json:"min,omitempty"`
			Max     *int    `json:"max,omitempty"`
		} `json:"text,omitempty"`
	} `json:"argument-specs"`
}

func (i GetDevicesCapabilityIntermediate) toRest() restmodels.DeviceCapability {
	return restmodels.DeviceCapability{
		Name:    i.Name,
		Updated: i.Updated,
		ArgumentSpecs: func() []restmodels.ArgumentSpec {
			var specs []restmodels.ArgumentSpec
			for _, argSpec := range i.ArgumentSpecs {
				spec := restmodels.ArgumentSpec{
					Name: argSpec.Name,
				}
				if argSpec.Boolean != nil {
					spec.Boolean = &restmodels.BooleanArgumentSpec{
						Default: argSpec.Boolean.Default,
					}
				}
				if argSpec.Numeric != nil {
					spec.Numeric = &restmodels.NumericArgumentSpec{
						Min:     argSpec.Numeric.Min,
						Max:     argSpec.Numeric.Max,
						Default: argSpec.Numeric.Default,
					}
				}
				if argSpec.Text != nil {
					spec.Text = &restmodels.TextArgumentSpec{
						Default: argSpec.Text.Default,
						Min:     argSpec.Text.Min,
						Max:     argSpec.Text.Max,
					}
				}
				specs = append(specs, spec)
			}
			return specs
		}(),
	}
}

type GetDevicesAttributeIntermediate struct {
	Name         string    `json:"name"`
	BooleanValue *float32  `json:"boolean"`
	NumericValue *float32  `json:"numeric"`
	TextValue    *string   `json:"text"`
	Updated      time.Time `json:"updated"`
}

func (i GetDevicesAttributeIntermediate) toRest() restmodels.Attribute {
	return restmodels.Attribute{
		Name:    i.Name,
		Updated: i.Updated,
		Boolean: func() *bool {
			if i.BooleanValue == nil {
				return nil
			}
			return &[]bool{*i.BooleanValue == 1}[0]
		}(),
		Numeric: i.NumericValue,
		Text:    i.TextValue,
	}
}

type queryAble interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

// paginationClause returns the SQL "LIMIT ? OFFSET ?" fragment and its arguments
// for the given pagination. A zero Limit means unbounded, in which case no
// clause is applied.
func paginationClause(pagination libquery.Pagination) (string, []any) {
	if pagination.Limit <= 0 {
		return "", nil
	}
	offset := pagination.Offset
	if offset < 0 {
		offset = 0
	}
	return " LIMIT ? OFFSET ?", []any{pagination.Limit, offset}
}

// countRows executes "SELECT COUNT(*) FROM <table> [WHERE <whereClause>]" and
// returns the total number of matching rows, ignoring pagination.
func countRows(ctx context.Context, tx queryAble, table string, whereClause string, variables []any) (int, error) {
	query := `SELECT COUNT(*) FROM ` + table
	if whereClause != "" {
		query += " WHERE " + whereClause
	}
	var total int
	row := tx.QueryRowContext(ctx, query, variables...)
	if err := row.Scan(&total); err != nil {
		return 0, err
	}
	return total, nil
}

// deviceSortFields are the fields "sort" may reference for GetDevices.
var deviceSortFields = map[string]string{"id": "id", "name": "name"}

func (persistence mariadbPersistence) GetDevices(ctx context.Context, filters []libquery.Filter, sorts []libquery.Sort, pagination libquery.Pagination) ([]restmodels.Device, int, error) {
	fields := []string{
		"id",
		"name",
		"bridgeIdentifier",
		"adapterId",
		"updated",
		"(SELECT COALESCE(JSON_ARRAYAGG(JSON_OBJECT(\"name\", name, \"boolean\", booleanValue, \"numeric\", numericValue, \"text\", textValue, \"updated\", DATE_FORMAT(updated, '%Y-%m-%dT%H:%i:%sZ'))), JSON_ARRAY()) FROM deviceAttributes WHERE deviceAttributes.deviceId = devices.id) as attributes",
		"(SELECT COALESCE(JSON_ARRAYAGG(JSON_OBJECT(\"name\", name, \"argument-specs\", argumentJsonSchema, \"updated\", DATE_FORMAT(updated, '%Y-%m-%dT%H:%i:%sZ'))), JSON_ARRAY()) FROM deviceCapabilities WHERE deviceId = devices.id) as capabilities",
		"(SELECT COALESCE(JSON_ARRAYAGG(groupId), JSON_ARRAY()) FROM groupDevices WHERE deviceId = devices.id) as groupIds",
		"(SELECT COALESCE(JSON_ARRAYAGG(JSON_OBJECT(\"name\", name)), JSON_ARRAY()) FROM deviceTriggers WHERE deviceTriggers.deviceId = devices.id) as triggers",
	}
	query := `SELECT ` + strings.Join(fields, ",") + ` FROM devices`
	attributeFilters, otherFilters := intermediaries.SplitAttributeFilters(filters)
	queryFragments, variables, err := libquery.Translate(otherFilters, deviceFilters)
	if err != nil {
		return nil, 0, err
	}
	attributeFragments, attributeValues, err := intermediaries.TranslateAttributeFiltersToQueryFragments(attributeFilters, "devices.id")
	if err != nil {
		return nil, 0, err
	}
	queryFragments = append(queryFragments, attributeFragments...)
	variables = append(variables, attributeValues...)
	whereClause := strings.Join(queryFragments, " AND ")
	if whereClause != "" {
		query += " WHERE " + whereClause
	}
	total, err := countRows(ctx, persistence.db, "devices", whereClause, variables)
	if err != nil {
		return nil, 0, err
	}
	orderBy, err := libquery.BuildOrderBy(sorts, deviceSortFields, "id ASC")
	if err != nil {
		return nil, 0, err
	}
	query += " ORDER BY " + orderBy
	limitClause, limitArgs := paginationClause(pagination)
	query += limitClause
	// Declared as [] rather than a nil var: the Huma handler's Body field is
	// typed []restmodels.Device, which Huma documents as a non-nullable
	// OpenAPI array - a nil slice here would encode to JSON `null` instead
	// of `[]` and violate that spec on a zero-row result.
	retDevices := []restmodels.Device{}
	rows, err := persistence.db.Query(query, append(append([]any{}, variables...), limitArgs...)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var device restmodels.Device
		var capabilitiesBytes []byte
		var attributesBytes []byte
		var triggerBytes []byte
		var groupIdsBytes []byte
		err = rows.Scan(&device.ID, &device.Name, &device.BridgeIdentifier, &device.AdapterId, &device.Updated, &attributesBytes, &capabilitiesBytes, &groupIdsBytes, &triggerBytes)
		if err != nil {
			return nil, 0, err
		}
		// Attributes
		var attributeIntermediates []GetDevicesAttributeIntermediate
		err = json.Unmarshal(attributesBytes, &attributeIntermediates)
		if err != nil {
			return nil, 0, err
		}
		for _, attribute := range attributeIntermediates {
			device.Attributes = append(device.Attributes, attribute.toRest())
		}
		// Capabilities
		var capabilityIntermediates []GetDevicesCapabilityIntermediate
		err = json.Unmarshal(capabilitiesBytes, &capabilityIntermediates)
		if err != nil {
			return nil, 0, err
		}
		device.Capabilities = []restmodels.DeviceCapability{}
		for _, capability := range capabilityIntermediates {
			device.Capabilities = append(device.Capabilities, capability.toRest())
		}
		// Group IDs
		err = json.Unmarshal(groupIdsBytes, &device.GroupIds)
		if err != nil {
			return nil, 0, err
		}
		// Append device to result list
		retDevices = append(retDevices, device)
	}
	return retDevices, total, rows.Err()
}

// GetAttributeStatistics returns, for each attribute name present in the
// deviceAttributes table (optionally restricted to names), how many devices
// store that attribute's value as each of the three possible types.
func (persistence mariadbPersistence) GetAttributeStatistics(ctx context.Context, names []string) ([]restmodels.AttributeStatistic, error) {
	query := `SELECT name, SUM(booleanValue IS NOT NULL), SUM(textValue IS NOT NULL), SUM(numericValue IS NOT NULL) FROM deviceAttributes`
	var args []any
	if len(names) > 0 {
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(names)), ",")
		query += " WHERE name IN (" + placeholders + ")"
		for _, name := range names {
			args = append(args, name)
		}
	}
	query += " GROUP BY name ORDER BY name ASC"
	rows, err := persistence.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	stats := []restmodels.AttributeStatistic{}
	for rows.Next() {
		var stat restmodels.AttributeStatistic
		if err := rows.Scan(&stat.Name, &stat.NBoolean, &stat.NText, &stat.NNumeric); err != nil {
			return nil, err
		}
		stats = append(stats, stat)
	}
	return stats, rows.Err()
}

func (persistence mariadbPersistence) DeleteGroup(ctx context.Context, storeIdentifier int) error {
	result, err := persistence.db.ExecContext(ctx, `DELETE FROM groups WHERE id = ?`, storeIdentifier)
	if err != nil {
		return err
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rowsAffected == 0 {
		return huma.Error404NotFound(fmt.Sprintf("group %d not found", storeIdentifier))
	}
	return nil
}

func (persistence mariadbPersistence) DeleteDevice(ctx context.Context, storeIdentifier int) error {
	result, err := persistence.db.ExecContext(ctx, `DELETE FROM devices WHERE id = ?`, storeIdentifier)
	if err != nil {
		return err
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rowsAffected == 0 {
		return huma.Error404NotFound(fmt.Sprintf("device %d not found", storeIdentifier))
	}
	return nil
}

// UpdateDeviceName sets the human-readable name of a device and returns the updated device.
func (persistence mariadbPersistence) UpdateDeviceName(ctx context.Context, storeIdentifier int, name string) (restmodels.Device, error) {
	// Note: rowsAffected from this UPDATE is not a reliable existence check, since
	// MySQL reports 0 affected rows when the new value equals the existing one.
	// Existence is instead verified by the GetDevices lookup below.
	_, err := persistence.db.ExecContext(ctx, `UPDATE devices SET name = ? WHERE id = ?`, name, storeIdentifier)
	if err != nil {
		return restmodels.Device{}, err
	}
	devices, _, err := persistence.GetDevices(ctx, []libquery.Filter{
		{Field: "id", Operator: "eq", Value: fmt.Sprintf("%d", storeIdentifier)},
	}, nil, libquery.Pagination{})
	if err != nil {
		return restmodels.Device{}, err
	}
	if len(devices) == 0 {
		return restmodels.Device{}, huma.Error404NotFound(fmt.Sprintf("device %d not found", storeIdentifier))
	}
	return devices[0], nil
}

// GetAttributeAudits
func (persistence mariadbPersistence) GetAttributeAudits(ctx context.Context, filters []libquery.Filter, pagination libquery.Pagination) ([]restmodels.AttributeAudit, int, error) {
	fields := []string{
		"id",
		"deviceId",
		"name",
		"timestamp",
		"oldBooleanValue",
		"oldNumericValue",
		"oldTextValue",
		"newBooleanValue",
		"newNumericValue",
		"newTextValue",
	}
	query := `SELECT ` + strings.Join(fields, ",") + ` FROM deviceAttributeAudit`
	queryFragments, variables, err := libquery.Translate(filters, deviceAttributeAuditFilters)
	if err != nil {
		return nil, 0, err
	}
	whereClause := strings.Join(queryFragments, " AND ")
	if whereClause != "" {
		query += " WHERE " + whereClause
	}
	total, err := countRows(ctx, persistence.db, "deviceAttributeAudit", whereClause, variables)
	if err != nil {
		return nil, 0, err
	}
	query += " ORDER BY id ASC"
	limitClause, limitArgs := paginationClause(pagination)
	query += limitClause
	retAudits := []restmodels.AttributeAudit{}
	rows, err := persistence.db.Query(query, append(append([]any{}, variables...), limitArgs...)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var audit restmodels.AttributeAudit
		err = rows.Scan(&audit.ID, &audit.DeviceID, &audit.Name, &audit.Timestamp, &audit.OldBooleanValue, &audit.OldNumericValue, &audit.OldTextValue, &audit.NewBooleanValue, &audit.NewNumericValue, &audit.NewTextValue)
		if err != nil {
			return nil, 0, err
		}
		retAudits = append(retAudits, audit)
	}
	return retAudits, total, rows.Err()
}

func toDbBoolean(value *bool) *float32 {
	if value == nil {
		return nil
	}
	if *value {
		return &[]float32{1}[0]
	}
	return &[]float32{0}[0]
}

type dbAttribute struct {
	Name         string
	BooleanValue *float32
	NumericValue *float32
	TextValue    *string
}

func getAttributeUpdated(ctx context.Context, tx queryAble, deviceId int, attributeName string) (time.Time, error) {
	var updated time.Time
	row := tx.QueryRowContext(ctx, `SELECT updated FROM deviceAttributes WHERE deviceId = ? AND name = ?`, deviceId, attributeName)
	if err := row.Scan(&updated); err != nil {
		return time.Time{}, err
	}
	return updated, nil
}

// Equal checks whether two dbAttributes are equal.
func (a dbAttribute) EqualRest(other ingestmodels.IngestAttribute) bool {
	if a.Name != other.Name {
		return false
	}
	dbBoolean := toDbBoolean(other.Boolean)
	// Not equal if one is nil and the other is not or if they are not equal
	// Boolean
	if (dbBoolean == nil) != (a.BooleanValue == nil) {
		return false
	}
	if dbBoolean != nil && a.BooleanValue != nil && *dbBoolean != *a.BooleanValue {
		return false
	}
	// Numeric
	if (other.Numeric == nil) != (a.NumericValue == nil) {
		return false
	}
	// Numeric comparison is even more tricky because float point numbers have rounding errors
	// and such, so we compare if the numbers are more than two decimal points apart from each other
	// In the database the type is DECIMAL(10,4), so we have some leeway
	if other.Numeric != nil && a.NumericValue != nil && math.Abs(float64(*other.Numeric)-float64(*a.NumericValue)) > 0.001 {
		return false
	}
	// Text
	if (other.Text == nil) != (a.TextValue == nil) {
		return false
	}
	if other.Text != nil && a.TextValue != nil && *other.Text != *a.TextValue {
		return false
	}
	// All checks passed, they are equal
	return true
}

func (persistence mariadbPersistence) PostDevice(ctx context.Context, device ingestmodels.IngestDevice) (int, []ingestmodels.IngestAttribute, error) {
	var foundId int
	tx, err := persistence.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, nil, err
	}

	defer tx.Rollback()
	row := tx.QueryRowContext(ctx, `SELECT id FROM devices WHERE bridgeIdentifier = ? AND adapterId = ?`, device.BridgeIdentifier, device.AdapterId)
	err = row.Scan(&foundId)
	if err != nil && err != sql.ErrNoRows {
		return 0, nil, err
	}

	var deviceId int
	var presentAttributes map[string]dbAttribute = make(map[string]dbAttribute)
	if foundId == 0 {
		rows := tx.QueryRowContext(ctx, `INSERT INTO devices (bridgeIdentifier, adapterId, updated) VALUES (?, ?, NOW()) RETURNING id`, device.BridgeIdentifier, device.AdapterId)
		err := rows.Scan(&deviceId)
		if err != nil {
			return 0, nil, err
		}
	} else {
		deviceId = foundId
		// Find already present attributes
		rows, err := tx.QueryContext(ctx, `SELECT name, booleanValue, numericValue, textValue FROM deviceAttributes WHERE deviceId = ?`, deviceId)
		if err != nil {
			return 0, nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var presentAttribute dbAttribute
			err = rows.Scan(&presentAttribute.Name, &presentAttribute.BooleanValue, &presentAttribute.NumericValue, &presentAttribute.TextValue)
			if err != nil {
				return 0, nil, err
			}
			presentAttributes[presentAttribute.Name] = presentAttribute
		}
	}
	var updatedAttributes []ingestmodels.IngestAttribute
	for _, attribute := range device.Attributes {
		// If the attributes is already present and is different, update it record for event updates later
		if presentAttribute, ok := presentAttributes[attribute.Name]; ok {
			if !presentAttribute.EqualRest(attribute) {
				_, err = tx.ExecContext(ctx, `UPDATE deviceAttributes SET booleanValue=?, numericValue=?, textValue=?, updated=NOW() WHERE deviceId=? AND name=?`, toDbBoolean(attribute.Boolean), attribute.Numeric, attribute.Text, deviceId, attribute.Name)
				if err != nil {
					return 0, nil, err
				}
				updated, err := getAttributeUpdated(ctx, tx, deviceId, attribute.Name)
				if err != nil {
					return 0, nil, err
				}
				updatedAttribute := attribute
				updatedAttribute.Updated = updated
				updatedAttributes = append(updatedAttributes, updatedAttribute)
			}
			// If equal, do nothing ...
		} else {
			// If the attribute is not present, insert it
			_, err = tx.ExecContext(ctx, `INSERT INTO deviceAttributes (deviceId, name, booleanValue, numericValue, textValue, updated) VALUES (?, ?, ?, ?, ?, NOW())`, deviceId, attribute.Name, toDbBoolean(attribute.Boolean), attribute.Numeric, attribute.Text)
			if err != nil {
				return 0, nil, err
			}
			updated, err := getAttributeUpdated(ctx, tx, deviceId, attribute.Name)
			if err != nil {
				return 0, nil, err
			}
			updatedAttribute := attribute
			updatedAttribute.Updated = updated
			updatedAttributes = append(updatedAttributes, updatedAttribute)
		}
	}
	deviceWasUpdated := len(updatedAttributes) > 0
	for _, capability := range device.Capabilities {
		// JSON encode ArgumentsJsonSchema so it can be saved in the database
		argumentsJsonSchema, err := json.Marshal(capability.ArgumentSpecs)
		if err != nil {
			return 0, nil, err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO deviceCapabilities (deviceId, name, argumentJsonSchema, updated) VALUES (?, ?, ?, NOW()) ON DUPLICATE KEY UPDATE argumentJsonSchema = VALUES(argumentJsonSchema), updated = NOW()`, deviceId, capability.Name, argumentsJsonSchema)
		if err != nil {
			return 0, nil, err
		}
		deviceWasUpdated = true
	}
	if deviceWasUpdated {
		_, err = tx.ExecContext(ctx, `UPDATE devices SET updated = GREATEST(updated, NOW()) WHERE id = ?`, deviceId)
		if err != nil {
			return 0, nil, err
		}
	}
	return deviceId, updatedAttributes, tx.Commit()
}

func (persistence mariadbPersistence) GetDeviceCapabilityForActivation(ctx context.Context, storeIdentifier int, capabilityName string) (intermediaries.DeviceCapabilityIntermediaryActivation, error) {
	capability := intermediaries.DeviceCapabilityIntermediaryActivation{}
	row := persistence.db.QueryRowContext(ctx, `SELECT bridgeIdentifier, deviceCapabilities.name, adapterId FROM deviceCapabilities INNER JOIN devices on deviceCapabilities.deviceId = devices.id WHERE deviceId = ? AND deviceCapabilities.name = ?`, storeIdentifier, capabilityName)
	err := row.Scan(&capability.BridgeIdentifier, &capability.Name, &capability.AdapterId)
	if err != nil {
		if err != sql.ErrNoRows {
			return intermediaries.DeviceCapabilityIntermediaryActivation{}, err
		}
		return intermediaries.DeviceCapabilityIntermediaryActivation{}, huma.Error404NotFound(fmt.Sprintf("capability %s not found for device %d", capabilityName, storeIdentifier))
	}
	return capability, nil
}

// groupFilters intentionally only offers "eq" on "id" (unlike deviceFilters,
// which also offers "in") - this preserves today's behavior pending a
// decision on whether the asymmetry is intentional or an oversight.
var groupFilters = map[string]libquery.FieldSpec{
	"bridge-identifier": libquery.Merge(libquery.EqualsOperator("bridgeIdentifier")),
	"id":                libquery.Merge(deviceIdEqualsOperator("id")),
	"adapter-id":        libquery.Merge(libquery.EqualsOperator("adapterId")),
	"name":              libquery.Merge(libquery.TextOperators("name")),
}

// groupSortFields are the fields "sort" may reference for GetGroups.
var groupSortFields = map[string]string{"id": "id", "name": "name"}

func (persistence mariadbPersistence) GetGroups(ctx context.Context, filters []libquery.Filter, sorts []libquery.Sort, pagination libquery.Pagination) ([]restmodels.Group, int, error) {
	return getGroupsTx(ctx, filters, sorts, pagination, persistence.db)
}

func getGroupsTx(ctx context.Context, filters []libquery.Filter, sorts []libquery.Sort, pagination libquery.Pagination, tx queryAble) ([]restmodels.Group, int, error) {
	fields := []string{
		"id",
		"bridgeIdentifier",
		"adapterId",
		"name",
		"updated",
		"(SELECT COALESCE(JSON_ARRAYAGG(JSON_OBJECT(\"name\", name, \"argument-specs\", argumentJsonSchema, \"updated\", DATE_FORMAT(updated, '%Y-%m-%dT%H:%i:%sZ'))), JSON_ARRAY()) FROM groupCapabilities WHERE groupId = groups.id) as capabilities",
		"(SELECT COALESCE(JSON_ARRAYAGG(deviceId), JSON_ARRAY()) FROM groupDevices WHERE groupId = groups.id) as deviceIds",
	}
	query := `SELECT ` + strings.Join(fields, ",") + ` FROM groups`
	queryFragments, variables, err := libquery.Translate(filters, groupFilters)
	if err != nil {
		return nil, 0, err
	}
	whereClause := strings.Join(queryFragments, " AND ")
	if whereClause != "" {
		query += " WHERE " + whereClause
	}
	total, err := countRows(ctx, tx, "groups", whereClause, variables)
	if err != nil {
		return nil, 0, err
	}
	orderBy, err := libquery.BuildOrderBy(sorts, groupSortFields, "id ASC")
	if err != nil {
		return nil, 0, err
	}
	query += " ORDER BY " + orderBy
	limitClause, limitArgs := paginationClause(pagination)
	query += limitClause
	// Declared as [] rather than a nil var: the Huma handler's Body field is
	// typed []restmodels.Group, which Huma documents as a non-nullable
	// OpenAPI array - a nil slice here would encode to JSON `null` instead
	// of `[]` and violate that spec on a zero-row result.
	groups := []restmodels.Group{}
	rows, err := tx.QueryContext(ctx, query, append(append([]any{}, variables...), limitArgs...)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var group restmodels.Group
		var capabilitiesBytes []byte
		var deviceIdsBytes []byte
		err = rows.Scan(&group.ID, &group.BridgeIdentifier, &group.AdapterId, &group.Name, &group.Updated, &capabilitiesBytes, &deviceIdsBytes)
		if err != nil {
			return nil, 0, err
		}
		err = json.Unmarshal(capabilitiesBytes, &group.Capabilities)
		if err != nil {
			return nil, 0, err
		}
		err = json.Unmarshal(deviceIdsBytes, &group.DeviceIds)
		if err != nil {
			return nil, 0, err
		}
		groups = append(groups, group)
	}
	return groups, total, rows.Err()
}

// groupSearchCandidatePoolSize is how many candidates round 1 (the SQL
// char_overlap_ratio pre-filter) selects for round 2 (Levenshtein ranking in
// Go) to choose the final results from.
const groupSearchCandidatePoolSize = 50

func (persistence mariadbPersistence) SearchGroupsByName(ctx context.Context, query string, limit int) ([]restmodels.GroupSearchResult, error) {
	return searchGroupsByNameTx(ctx, query, limit, persistence.db)
}

func searchGroupsByNameTx(ctx context.Context, query string, limit int, tx queryAble) ([]restmodels.GroupSearchResult, error) {
	trimmedQuery := strings.TrimSpace(query)
	if trimmedQuery == "" {
		return []restmodels.GroupSearchResult{}, nil
	}
	candidatePoolSize := groupSearchCandidatePoolSize
	if limit > candidatePoolSize {
		candidatePoolSize = limit
	}
	// Round 1: cheap character-overlap heuristic in SQL to pick a candidate
	// pool, since MariaDB has no built-in Levenshtein support here.
	rows, err := tx.QueryContext(
		ctx,
		`SELECT id, name FROM groups ORDER BY char_overlap_ratio(?, name) DESC, id ASC LIMIT ?`,
		trimmedQuery, candidatePoolSize,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type scoredGroup struct {
		id         int
		name       string
		similarity float64
	}
	var candidates []scoredGroup
	queryRunes := []rune(strings.ToLower(trimmedQuery))
	for rows.Next() {
		var id int
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		nameRunes := []rune(strings.ToLower(name))
		distance := levenshteinDistance(queryRunes, nameRunes)
		maxLen := len(queryRunes)
		if len(nameRunes) > maxLen {
			maxLen = len(nameRunes)
		}
		similarity := 1.0
		if maxLen > 0 {
			similarity = 1 - float64(distance)/float64(maxLen)
		}
		candidates = append(candidates, scoredGroup{id: id, name: name, similarity: similarity})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Round 2: re-rank the candidate pool by actual Levenshtein similarity.
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].similarity > candidates[j].similarity
	})
	if len(candidates) > limit {
		candidates = candidates[:limit]
	}

	results := make([]restmodels.GroupSearchResult, 0, len(candidates))
	for _, c := range candidates {
		results = append(results, restmodels.GroupSearchResult{
			ID:        c.id,
			Name:      c.name,
			Relevance: fmt.Sprintf("%.4f", c.similarity),
		})
	}
	return results, nil
}

// levenshteinDistance returns the classic edit distance between a and b,
// operating on runes so multi-byte characters count as one each.
func levenshteinDistance(a, b []rune) int {
	if len(a) == 0 {
		return len(b)
	}
	if len(b) == 0 {
		return len(a)
	}
	prev := make([]int, len(b)+1)
	curr := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		curr[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			curr[j] = min(prev[j]+1, curr[j-1]+1, prev[j-1]+cost)
		}
		prev, curr = curr, prev
	}
	return prev[len(b)]
}

func (persistence mariadbPersistence) PostGroup(ctx context.Context, group ingestmodels.IngestGroup) ([]string, error) {
	tx, err := persistence.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	unmapped, err := postGroupTx(ctx, group, tx)
	if err != nil {
		return nil, err
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return unmapped, nil
}

// resolveDeviceBridgeIdentifiersTx maps an adapter's device bridge identifiers
// to store device IDs. Matching is scoped to adapterId, since bridge
// identifiers are only unique per adapter. Identifiers with no matching device
// come back as unmapped, in input order with duplicates removed.
func resolveDeviceBridgeIdentifiersTx(ctx context.Context, adapterId int, bridgeIdentifiers []string, tx queryAble) (deviceIds []int, unmapped []string, err error) {
	deviceIds = []int{}
	unmapped = []string{}
	unique := []string{}
	for _, bridgeIdentifier := range bridgeIdentifiers {
		if !slices.Contains(unique, bridgeIdentifier) {
			unique = append(unique, bridgeIdentifier)
		}
	}
	if len(unique) == 0 {
		return deviceIds, unmapped, nil
	}
	placeholders := strings.TrimSuffix(strings.Repeat("?,", len(unique)), ",")
	args := []any{adapterId}
	for _, bridgeIdentifier := range unique {
		args = append(args, bridgeIdentifier)
	}
	rows, err := tx.QueryContext(ctx, `SELECT id, bridgeIdentifier FROM devices WHERE adapterId = ? AND bridgeIdentifier IN (`+placeholders+`)`, args...)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	found := map[string]int{}
	for rows.Next() {
		var id int
		var bridgeIdentifier string
		if err := rows.Scan(&id, &bridgeIdentifier); err != nil {
			return nil, nil, err
		}
		found[bridgeIdentifier] = id
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	for _, bridgeIdentifier := range unique {
		if id, ok := found[bridgeIdentifier]; ok {
			deviceIds = append(deviceIds, id)
		} else {
			unmapped = append(unmapped, bridgeIdentifier)
		}
	}
	return deviceIds, unmapped, nil
}

func postGroupTx(ctx context.Context, group ingestmodels.IngestGroup, tx queryAble) ([]string, error) {
	foundGroups, _, err := getGroupsTx(ctx, []libquery.Filter{
		{
			Field:    "bridge-identifier",
			Operator: "eq",
			Value:    group.BridgeIdentifier,
		},
		{
			Field:    "adapter-id",
			Operator: "eq",
			Value:    fmt.Sprintf("%d", group.AdapterId),
		},
	}, nil, libquery.Pagination{}, tx)
	if err != nil {
		return nil, err
	}
	var groupId int
	deviceIdsInGroup := []int{}
	if len(foundGroups) == 0 {
		result := tx.QueryRowContext(ctx, `INSERT INTO groups (bridgeIdentifier, adapterId, name) VALUES (?, ?, ?) RETURNING id`, group.BridgeIdentifier, group.AdapterId, group.Name)
		if result == nil {
			return nil, fmt.Errorf("failed to insert group: QueryRowContext returned nil")
		}
		err := result.Scan(&groupId)
		if err != nil {
			return nil, err
		}
	} else {
		groupId = foundGroups[0].ID
		deviceIdsInGroup = foundGroups[0].DeviceIds
		_, err := tx.ExecContext(ctx, `UPDATE groups SET name = ? WHERE id = ?`, group.Name, groupId)
		if err != nil {
			return nil, err
		}
	}
	// Update capabilities
	for _, capability := range group.Capabilities {
		argumentsJsonSchema, err := json.Marshal(capability.ArgumentSpecs)
		if err != nil {
			return nil, err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO groupCapabilities (groupId, name, argumentJsonSchema, updated) VALUES (?, ?, ?, NOW()) ON DUPLICATE KEY UPDATE argumentJsonSchema = VALUES(argumentJsonSchema), updated = NOW()`, groupId, capability.Name, argumentsJsonSchema)
		if err != nil {
			return nil, err
		}
	}
	// Sync membership. Only devices that could be mapped are members; the
	// unmapped identifiers are reported back to the caller, never stored.
	// Membership is informational and must never drive triggering.
	desiredDeviceIds, unmapped, err := resolveDeviceBridgeIdentifiersTx(ctx, group.AdapterId, group.DeviceBridgeIdentifiers, tx)
	if err != nil {
		return nil, err
	}
	// // Add missing devices
	for _, deviceId := range desiredDeviceIds {
		if slices.Contains(deviceIdsInGroup, deviceId) {
			continue
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO groupDevices (groupId, deviceId) VALUES (?, ?)`, groupId, deviceId)
		if err != nil {
			return nil, err
		}
	}
	// // Remove devices that are not in the new list
	for _, deviceId := range deviceIdsInGroup {
		if !slices.Contains(desiredDeviceIds, deviceId) {
			_, err = tx.ExecContext(ctx, `DELETE FROM groupDevices WHERE groupId = ? AND deviceId = ?`, groupId, deviceId)
			if err != nil {
				return nil, err
			}
		}
	}
	return unmapped, nil
}

func (persistence mariadbPersistence) WriteCapabilityTriggerAudit(ctx context.Context, deviceId int, capabilityName string, success bool, errorMessage *string, arguments string) error {
	_, err := persistence.db.ExecContext(ctx,
		`INSERT INTO deviceCapabilityTriggerAudit (deviceId, name, success, errorMessage, arguments) VALUES (?, ?, ?, ?, ?)`,
		deviceId, capabilityName, success, errorMessage, arguments,
	)
	return err
}

func (persistence mariadbPersistence) GetCapabilityTriggerAudits(ctx context.Context, deviceId int, pagination libquery.Pagination) ([]restmodels.CapabilityTriggerAudit, int, error) {
	if pagination.Limit <= 0 {
		pagination.Limit = 50
	}
	total, err := countRows(ctx, persistence.db, "deviceCapabilityTriggerAudit", "deviceId = ?", []any{deviceId})
	if err != nil {
		return nil, 0, err
	}
	limitClause, limitArgs := paginationClause(pagination)
	rows, err := persistence.db.QueryContext(ctx,
		`SELECT id, deviceId, name, success, errorMessage, timestamp, arguments FROM deviceCapabilityTriggerAudit WHERE deviceId = ? ORDER BY timestamp DESC`+limitClause,
		append([]any{deviceId}, limitArgs...)...,
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var audits []restmodels.CapabilityTriggerAudit
	for rows.Next() {
		var audit restmodels.CapabilityTriggerAudit
		if err := rows.Scan(&audit.ID, &audit.DeviceID, &audit.Name, &audit.Success, &audit.ErrorMessage, &audit.Timestamp, &audit.Arguments); err != nil {
			return nil, 0, err
		}
		audits = append(audits, audit)
	}
	return audits, total, rows.Err()
}

func (persistence mariadbPersistence) WriteGroupCapabilityTriggerAudit(ctx context.Context, groupId int, capabilityName string, success bool, errorMessage *string, arguments string) error {
	_, err := persistence.db.ExecContext(ctx,
		`INSERT INTO groupCapabilityTriggerAudit (groupId, name, success, errorMessage, arguments) VALUES (?, ?, ?, ?, ?)`,
		groupId, capabilityName, success, errorMessage, arguments,
	)
	return err
}

func (persistence mariadbPersistence) GetGroupCapabilityTriggerAudits(ctx context.Context, groupId int, pagination libquery.Pagination) ([]restmodels.GroupCapabilityTriggerAudit, int, error) {
	if pagination.Limit <= 0 {
		pagination.Limit = 50
	}
	total, err := countRows(ctx, persistence.db, "groupCapabilityTriggerAudit", "groupId = ?", []any{groupId})
	if err != nil {
		return nil, 0, err
	}
	limitClause, limitArgs := paginationClause(pagination)
	rows, err := persistence.db.QueryContext(ctx,
		`SELECT id, groupId, name, success, errorMessage, timestamp, arguments FROM groupCapabilityTriggerAudit WHERE groupId = ? ORDER BY timestamp DESC`+limitClause,
		append([]any{groupId}, limitArgs...)...,
	)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var audits []restmodels.GroupCapabilityTriggerAudit
	for rows.Next() {
		var audit restmodels.GroupCapabilityTriggerAudit
		if err := rows.Scan(&audit.ID, &audit.GroupID, &audit.Name, &audit.Success, &audit.ErrorMessage, &audit.Timestamp, &audit.Arguments); err != nil {
			return nil, 0, err
		}
		audits = append(audits, audit)
	}
	return audits, total, rows.Err()
}

func (persistence mariadbPersistence) GetGroupCapabilityForActivation(ctx context.Context, storeIdentifier int, capabilityName string) (intermediaries.GroupCapabilityIntermediaryActivation, error) {
	capability := intermediaries.GroupCapabilityIntermediaryActivation{}
	row := persistence.db.QueryRowContext(ctx, `SELECT bridgeIdentifier, groupCapabilities.name, adapterId FROM groupCapabilities INNER JOIN groups on groupCapabilities.groupId = groups.id WHERE groupId = ? AND groupCapabilities.name = ?`, storeIdentifier, capabilityName)
	err := row.Scan(&capability.BridgeIdentifier, &capability.Name, &capability.AdapterId)
	if err != nil {
		if err != sql.ErrNoRows {
			return intermediaries.GroupCapabilityIntermediaryActivation{}, err
		}
		return intermediaries.GroupCapabilityIntermediaryActivation{}, huma.Error404NotFound(fmt.Sprintf("capability %s not found for group %d", capabilityName, storeIdentifier))
	}
	return capability, err
}
