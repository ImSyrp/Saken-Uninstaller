//go:build windows

package system

import (
	"context"
	"fmt"
	"strings"

	"github.com/go-ole/go-ole"
	"github.com/go-ole/go-ole/oleutil"
)

const wbemQueryFastForwardFlags = int32(0x30) // wbemFlagForwardOnly (0x20) | wbemFlagReturnImmediately (0x10)

// staWMIService is strictly confined to the persistent COM STA actor thread.
var staWMIService *ole.IDispatch

func resetWMIServiceOnSTA() {
	if staWMIService != nil {
		staWMIService.Release()
		staWMIService = nil
	}
}

func getWMIServiceOnSTA() (*ole.IDispatch, error) {
	if staWMIService != nil {
		return staWMIService, nil
	}
	unknown, err := oleutil.CreateObject("WbemScripting.SWbemLocator")
	if err != nil {
		return nil, err
	}
	defer unknown.Release()

	locator, err := unknown.QueryInterface(ole.IID_IDispatch)
	if err != nil {
		return nil, err
	}
	defer locator.Release()

	serviceVar, err := oleutil.CallMethod(locator, "ConnectServer", ".", `root\cimv2`)
	if err != nil {
		return nil, err
	}
	service := serviceVar.ToIDispatch()
	if service == nil {
		_ = serviceVar.Clear()
		return nil, fmt.Errorf("WMI ConnectServer returned nil dispatch")
	}
	staWMIService = service
	return service, nil
}

func execWMIQueryOnSTA(ctx context.Context, service *ole.IDispatch, wql string, fields []string) ([]map[string]string, error) {
	itemsVar, err := oleutil.CallMethod(service, "ExecQuery", wql, "WQL", wbemQueryFastForwardFlags)
	if err != nil {
		return nil, err
	}
	defer itemsVar.Clear()

	items := itemsVar.ToIDispatch()
	if items == nil {
		return nil, fmt.Errorf("WMI ExecQuery returned nil dispatch")
	}

	rows := make([]map[string]string, 0, 32)
	err = oleutil.ForEach(items, func(v *ole.VARIANT) error {
		if ctx != nil && ctx.Err() != nil {
			return ctx.Err()
		}
		item := v.ToIDispatch()
		if item == nil {
			return nil
		}
		row := make(map[string]string, len(fields))
		for _, field := range fields {
			propVar, propErr := oleutil.GetProperty(item, field)
			if propErr != nil {
				continue
			}
			if propVar != nil {
				row[field] = formatOLEVariantString(propVar)
				_ = propVar.Clear()
			}
		}
		rows = append(rows, row)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func queryWMIRows(ctx context.Context, wql string, fields []string) ([]map[string]string, error) {
	var rows []map[string]string
	err := runOnSTA(ctx, func() error {
		service, err := getWMIServiceOnSTA()
		if err != nil {
			return err
		}
		res, qErr := execWMIQueryOnSTA(ctx, service, wql, fields)
		if qErr != nil && (ctx == nil || ctx.Err() == nil) {
			// Reconnect once if a cached WMI COM proxy disconnected.
			resetWMIServiceOnSTA()
			service, err = getWMIServiceOnSTA()
			if err != nil {
				return err
			}
			res, qErr = execWMIQueryOnSTA(ctx, service, wql, fields)
			if qErr != nil {
				resetWMIServiceOnSTA()
				return qErr
			}
		} else if qErr != nil {
			return qErr
		}
		rows = res
		return nil
	})
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func formatOLEVariantString(v *ole.VARIANT) string {
	if v == nil || v.VT == ole.VT_NULL || v.VT == ole.VT_EMPTY {
		return ""
	}
	val := v.Value()
	if val == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(val))
}
