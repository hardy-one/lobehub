package api

import (
	"fmt"

	"google.golang.org/protobuf/types/known/timestamppb"

	modelv1 "github.com/hardy-one/lobehub-native/gen/go/lobehub/v1/model"
	"github.com/hardy-one/lobehub-native/internal/domain/model/app"
	"github.com/hardy-one/lobehub-native/internal/domain/model/store"
)

func copyBool(value *bool) *bool {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}

func mapProviderListItem(item store.ProviderListItem) *modelv1.ProviderListItem {
	return &modelv1.ProviderListItem{
		Id:          item.ID,
		Name:        copyString(item.Name),
		Description: copyString(item.Description),
		Logo:        copyString(item.Logo),
		Enabled:     copyBool(item.Enabled),
		Sort:        copyInt32(item.Sort),
		Source:      copyString(item.Source),
	}
}

func mapProviderView(view *app.ProviderView) (*modelv1.Provider, error) {
	if view == nil {
		return nil, fmt.Errorf("nil provider view")
	}
	record := view.Record
	settings, err := mapJSONStruct(record.Settings)
	if err != nil {
		return nil, err
	}
	config, err := mapJSONStruct(record.Config)
	if err != nil {
		return nil, err
	}
	message := &modelv1.Provider{
		Id:            record.ID,
		Name:          copyString(record.Name),
		Description:   copyString(record.Description),
		Logo:          copyString(record.Logo),
		Enabled:       copyBool(record.Enabled),
		Sort:          copyInt32(record.Sort),
		Source:        copyString(record.Source),
		FetchOnClient: copyBool(record.FetchOnClient),
		CheckModel:    copyString(record.CheckModel),
		Settings:      settings,
		Config:        config,
		WorkspaceId:   copyString(record.WorkspaceID),
		CreatedAt:     timestamppb.New(record.CreatedAt),
		UpdatedAt:     timestamppb.New(record.UpdatedAt),
	}
	if !view.Redacted && view.KeyVaults != nil {
		keyVaults, mapErr := mapJSONStruct(view.KeyVaults)
		if mapErr != nil {
			return nil, mapErr
		}
		message.KeyVaults = keyVaults
	}
	return message, nil
}

func mapModelRecord(record *store.ModelRecord) (*modelv1.Model, error) {
	if record == nil {
		return nil, fmt.Errorf("nil model record")
	}
	abilities, err := mapJSONStruct(record.Abilities)
	if err != nil {
		return nil, err
	}
	parameters, err := mapJSONStruct(record.Parameters)
	if err != nil {
		return nil, err
	}
	pricing, err := mapJSONStruct(record.Pricing)
	if err != nil {
		return nil, err
	}
	config, err := mapJSONStruct(record.Config)
	if err != nil {
		return nil, err
	}
	settings, err := mapJSONStruct(record.Settings)
	if err != nil {
		return nil, err
	}
	return &modelv1.Model{
		Id:                  record.ID,
		ProviderId:          record.ProviderID,
		DisplayName:         copyString(record.DisplayName),
		Description:         copyString(record.Description),
		Organization:        copyString(record.Organization),
		Enabled:             copyBool(record.Enabled),
		Type:                record.Type,
		Sort:                copyInt32(record.Sort),
		Source:              copyString(record.Source),
		ReleasedAt:          copyString(record.ReleasedAt),
		ContextWindowTokens: copyInt32(record.ContextWindowTokens),
		Abilities:           abilities,
		Parameters:          parameters,
		Pricing:             pricing,
		Config:              config,
		Settings:            settings,
		SdkType:             copyString(record.SDKType),
		UserId:              record.UserID,
		WorkspaceId:         copyString(record.WorkspaceID),
		AccessedAt:          timestamppb.New(record.AccessedAt),
		CreatedAt:           timestamppb.New(record.CreatedAt),
		UpdatedAt:           timestamppb.New(record.UpdatedAt),
	}, nil
}

func mapModelWrite(msg *modelv1.ModelWrite) (app.ModelBatchItem, error) {
	if msg == nil {
		return app.ModelBatchItem{}, fmt.Errorf("nil model write")
	}
	item := app.ModelBatchItem{
		ID:                  msg.GetId(),
		DisplayName:         msg.DisplayName,
		Description:         msg.Description,
		Organization:        msg.Organization,
		Enabled:             msg.Enabled,
		Type:                msg.Type,
		Sort:                msg.Sort,
		Source:              msg.Source,
		ReleasedAt:          msg.ReleasedAt,
		ContextWindowTokens: msg.ContextWindowTokens,
		SDKType:             msg.SdkType,
	}
	if msg.Abilities != nil {
		item.Abilities = store.Some(msg.Abilities.AsMap())
	}
	if msg.Parameters != nil {
		item.Parameters = store.Some(msg.Parameters.AsMap())
	}
	if msg.Pricing != nil {
		item.Pricing = store.Some(msg.Pricing.AsMap())
	}
	if msg.Config != nil {
		item.Config = store.Some(msg.Config.AsMap())
	}
	if msg.Settings != nil {
		item.Settings = store.Some(msg.Settings.AsMap())
	}
	return item, nil
}

// optionalNullableText preserves proto3 optional presence: unset leaves the
// column untouched, an explicit empty string clears it to NULL.
func optionalNullableText(value *string) store.Optional[*string] {
	if value == nil {
		return store.None[*string]()
	}
	if *value == "" {
		return store.Some[*string](nil)
	}
	return store.Some(value)
}

func mapProviderSorts(items []*modelv1.ProviderSort) []app.ProviderOrderItem {
	out := make([]app.ProviderOrderItem, 0, len(items))
	for _, item := range items {
		if item == nil {
			continue
		}
		out = append(out, app.ProviderOrderItem{ID: item.GetId(), Sort: item.GetSort()})
	}
	return out
}

func mapModelSorts(items []*modelv1.ModelSort) []app.ModelOrderItem {
	out := make([]app.ModelOrderItem, 0, len(items))
	for _, item := range items {
		if item == nil {
			continue
		}
		out = append(out, app.ModelOrderItem{
			ID:   item.GetId(),
			Sort: item.GetSort(),
			Type: item.Type,
		})
	}
	return out
}
