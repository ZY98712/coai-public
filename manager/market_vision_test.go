package manager

import (
	"chat/admin"
	"chat/globals"
	"testing"
)

func TestMarketMarksVisionModels(t *testing.T) {
	models := admin.MarketModelList{{Id: "gpt-6.2-sol"}, {Id: "gpt-image-2"}, {Id: "deepseek-chat"}, {Id: "custom", VisionModel: true}}
	got := marketWithVision(models)
	want := []bool{true, true, false, true}
	for i, m := range got {
		if m.VisionModel != want[i] {
			t.Errorf("%s: vision_model = %v", m.Id, m.VisionModel)
		}
	}
	if models[0].VisionModel {
		t.Error("the saved market list must not be modified")
	}
}

func TestRetiredModelsAreHidden(t *testing.T) {
	got := marketWithVision(admin.MarketModelList{{Id: "gpt-4"}, {Id: "gpt-4-turbo"}, {Id: "gpt-6.2-sol"}, {Id: "gpt-6-luna"}, {Id: "gpt-4o-mini"}})
	if len(got) != 2 || got[0].Id != "gpt-6.2-sol" || got[1].Id != "gpt-6-luna" {
		t.Fatalf("market: %+v", got)
	}
	// A delisted default model passes the flag to its replacement...
	got = marketWithVision(admin.MarketModelList{{Id: "gpt-6-luna"}, {Id: "gpt-6.1-sol", Default: true}, {Id: "gpt-6.2-sol"}})
	if len(got) != 2 || got[0].Default || !got[1].Default || got[1].Id != "gpt-6.2-sol" {
		t.Fatalf("default: %+v", got)
	}
	// ...unless another model is the default already.
	got = marketWithVision(admin.MarketModelList{{Id: "gpt-6-luna", Default: true}, {Id: "gpt-6.1-sol", Default: true}, {Id: "gpt-6.2-sol"}})
	if !got[0].Default || got[1].Default {
		t.Fatalf("existing default: %+v", got)
	}
	list := withoutRetired(globals.ListModels{Object: "list", Data: []globals.ListModelsItem{{Id: "gpt-3.5-turbo"}, {Id: "gpt-6-luna"}}})
	if len(list.Data) != 1 || list.Data[0].Id != "gpt-6-luna" {
		t.Fatalf("models: %+v", list)
	}
	if relayErrorStatus("quota_exceeded_error", globals.CheckRetiredModel("gpt-4")) != 404 {
		t.Fatal("a retired model is a 404")
	}
}
