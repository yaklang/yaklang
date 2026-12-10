package ssa

import (
	"encoding/json"
	"fmt"
	"sync"
	"testing"
)

// A BasicBlock is persisted while the compile may still update its condition.
// The snapshot handed to json.Marshal must be a copy: the writer takes the
// block's condition lock, so a serializer that reads the live map or the live
// slices after unlocking races with it. Run with -race.
func TestBasicBlockConditionSnapshotIsRaceFree(t *testing.T) {
	block := &BasicBlock{}
	block.SetConditionFromValue(block, "init")
	block.SetConditionInstID(1)

	stop := make(chan struct{})
	var writer sync.WaitGroup
	writer.Add(1)
	go func() {
		defer writer.Done()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			block.SetConditionFromValue(block, fmt.Sprintf("writer-%d", i))
			block.SetConditionInstID(int64(i + 2))
		}
	}()

	var reader sync.WaitGroup
	reader.Add(1)
	go func() {
		defer reader.Done()
		for i := 0; i < 5000; i++ {
			params := marshalExtraInformation(block)
			if _, err := json.Marshal(params); err != nil {
				t.Errorf("marshal snapshot: %v", err)
				return
			}
		}
	}()

	reader.Wait()
	close(stop)
	writer.Wait()

	// The last snapshot must still carry a readable condition summary.
	params := marshalExtraInformation(block)
	if _, err := json.Marshal(params); err != nil {
		t.Fatalf("marshal final snapshot: %v", err)
	}
	meta, ok := params["block_condition_meta"].(map[string]any)
	if !ok {
		t.Fatalf("block_condition_meta missing or wrong type: %#v", params["block_condition_meta"])
	}
	if _, ok := meta["schema_version"]; !ok {
		t.Errorf("snapshot lost schema_version: %#v", meta)
	}
}
