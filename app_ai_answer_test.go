package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"workbench/model"
	"workbench/service"
)

// TestValidateAiAnswer_RejectBranches 补答前置校验的拒绝分支与正常放行。
// 各拒绝分支均返回含可读原因的错误文案，供前端展示并引导「转到 AI 对话运行」。
func TestValidateAiAnswer_RejectBranches(t *testing.T) {
	done := func() *model.AiTaskState {
		return &model.AiTaskState{TaskID: "aitask-1", FunctionID: "workbench-release", SessionID: "sess-123"}
	}
	cases := []struct {
		name     string
		state    *model.AiTaskState
		canceled bool
		answer   string
		wantErr  string
	}{
		{"任务不存在或已完成并关闭", nil, false, "确认发版", "转到 AI 对话运行"},
		{"原任务无会话 id", &model.AiTaskState{TaskID: "aitask-1", SessionID: ""}, false, "确认发版", "原任务无会话 id"},
		{"任务仍在运行", &model.AiTaskState{TaskID: "aitask-1", SessionID: "sess-123", Running: true}, false, "确认发版", "仍在运行或排队中"},
		{"任务仍在排队", &model.AiTaskState{TaskID: "aitask-1", SessionID: "sess-123", Queued: true}, false, "确认发版", "仍在运行或排队中"},
		{"任务已取消但会话 id 仍在", done(), true, "确认发版", "任务已取消"},
		{"回答为空串", done(), false, "", "回答内容不能为空"},
		{"回答仅空白字符", done(), false, " \t\n  ", "回答内容不能为空"},
		{"已完成且有会话 id 的正常补答放行", done(), false, "  确认发版 v1.0.7  ", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateAiAnswer(tc.state, tc.canceled, tc.answer)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("正常补答应放行，实际报错: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("期望拒绝并返回错误，实际放行")
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("错误文案应含 %q，实际 %q", tc.wantErr, err.Error())
			}
		})
	}
}

// TestRunAiAnswer_UnknownTaskNoProcess 任务不存在时 RunAiAnswer 直接拒绝：
// 不进入 RunStage（不读/写配置文件、不注册排队任务），即不启动 claude 子进程。
func TestRunAiAnswer_UnknownTaskNoProcess(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "ai_functions.json")
	svc := service.NewAiFunctionService(context.Background(), cfg)
	app := &App{AppServices: &AppServices{aiFuncSvc: svc}}

	taskID, err := app.RunAiAnswer("aitask-not-exist", "确认发版")
	if err == nil {
		t.Fatal("任务不存在时应返回错误")
	}
	if taskID != "" {
		t.Errorf("校验拒绝时不应返回任务 id，实际 %q", taskID)
	}
	if !strings.Contains(err.Error(), "转到 AI 对话运行") {
		t.Errorf("错误应引导「转到 AI 对话运行」，实际 %q", err.Error())
	}
	// RunStage 首步 loadFunction 会读/创建配置文件；校验短路后文件不应出现。
	if _, statErr := os.Stat(cfg); !os.IsNotExist(statErr) {
		t.Errorf("校验拒绝后不应触发 RunStage 的配置读取/落盘: %v", statErr)
	}
	status := svc.GetConcurrencyStatus()
	if status.Running != 0 || status.Queued != 0 {
		t.Errorf("校验拒绝后不应注册排队/运行任务: %+v", status)
	}
}
