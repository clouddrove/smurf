package terraform

import (
	"encoding/json"
	"testing"

	tfjson "github.com/hashicorp/terraform-json"
)

func TestShowHidesSensitiveAttributes(t *testing.T) {
	got := visibleAttributes(&tfjson.StateResource{
		AttributeValues: map[string]interface{}{"name": "web", "password": "hunter2", "nested": []interface{}{map[string]interface{}{"key": "hunter2", "id": "1"}}},
		SensitiveValues: json.RawMessage(`{"password": true, "nested": [{"key": true}]}`),
	})
	nested := got["nested"].([]interface{})[0].(map[string]interface{})
	if got["name"] != "web" || got["password"] != sensitiveHidden || nested["key"] != sensitiveHidden || nested["id"] != "1" {
		t.Errorf("got %v", got)
	}
}
