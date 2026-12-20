package seed

import (
	"errors"
	"fmt"
	"strings"

	"github.com/istu-pro-dev/timetable/backend/internal/domain"
	roomingest "github.com/istu-pro-dev/timetable/backend/internal/ingest/rooms"
)

// PortableRooms adapts eligible parsed rooms to portable references. buildingKeys maps exact
// source building labels to stable portable building keys; typeCodes maps exact source type labels
// to declared portable room-type codes. The conversion is all-or-nothing so no mapping error can
// silently drop an otherwise eligible room.
func PortableRooms(result roomingest.Result, buildingKeys, typeCodes map[string]string) ([]PortableRoom, error) {
	rooms := make([]PortableRoom, 0, len(result.Rooms))
	var errs []error
	for _, source := range result.Rooms {
		if !source.Eligible {
			continue
		}
		where := fmt.Sprintf("source row %d", source.Row)
		rowHasError := false
		buildingKey := buildingKeys[strings.TrimSpace(source.Building)]
		if strings.TrimSpace(buildingKey) == "" {
			errs = append(errs, fmt.Errorf("%s: no portable building mapping", where))
			rowHasError = true
		}
		typeCode := typeCodes[strings.TrimSpace(source.Type)]
		if strings.TrimSpace(typeCode) == "" {
			errs = append(errs, fmt.Errorf("%s: no portable room-type mapping", where))
			rowHasError = true
		}
		if source.Capacity == nil || *source.Capacity <= 0 || strings.TrimSpace(source.Number) == "" {
			errs = append(errs, fmt.Errorf("%s: eligible room has invalid number or capacity", where))
			rowHasError = true
		}
		if rowHasError {
			continue
		}
		equipment := splitEquipment(source.Equipment)
		rooms = append(rooms, PortableRoom{
			SourceDepartment: source.Department,
			SourceFloor:      source.Floor,
			SourceStatus:     source.StatusCode,
			Key:              roomKey(buildingKey, source.Number),
			Building:         buildingKey,
			Name:             strings.TrimSpace(source.Number),
			Type:             typeCode,
			Capacity:         *source.Capacity,
			Equipment:        domain.NormalizeEquipment(equipment),
		})
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return rooms, nil
}

func roomKey(building, number string) string {
	building = strings.TrimSpace(building)
	number = strings.TrimSpace(number)
	return fmt.Sprintf("%d:%s:%s", len(building), building, number)
}

func splitEquipment(value string) []string {
	return strings.FieldsFunc(value, func(r rune) bool {
		return r == ';' || r == ',' || r == '\n' || r == '\r'
	})
}
