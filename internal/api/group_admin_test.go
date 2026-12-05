package api

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"google.golang.org/protobuf/encoding/protowire"
)

// ---------------------------------------------------------------------------
// shared helpers for the group administration tests
//
// The generic testAppend*/testStatusBytes/testStatusResponse/newTestClient/
// writeProtoResp/writeJSONResp/parseRequestField*/asAPIError helpers live in
// chat_test.go, client_test.go and contacts_test.go.

const (
	groupAdminTestToken       = "tok-admin"
	groupAdminSuccessJSON     = `{"code":1,"msg":"success"}`
	groupAdminProtoMediaType  = "application/x-protobuf"
	groupAdminJSONMediaPrefix = "application/json"
)

// groupAdminProtoTestClient starts an httptest server asserting the request
// shape of one protobuf endpoint, hands the raw request body to checkBody and
// replies with resp.
func groupAdminProtoTestClient(t *testing.T, path string, checkBody func(t *testing.T, body []byte), resp []byte) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != path {
			t.Errorf("unexpected request %s %s, want POST %s", r.Method, r.URL.Path, path)
		}
		if got := r.Header.Get("token"); got != groupAdminTestToken {
			t.Errorf("token header = %q, want %q", got, groupAdminTestToken)
		}
		if got := r.Header.Get("Content-Type"); got != groupAdminProtoMediaType {
			t.Errorf("Content-Type = %q, want %q", got, groupAdminProtoMediaType)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read request body: %v", err)
		}
		if checkBody != nil {
			checkBody(t, body)
		}
		writeProtoResp(w, resp)
	}))
	t.Cleanup(srv.Close)

	client := newTestClient(t)
	client.BaseURL = srv.URL
	return client
}

// groupAdminJSONTestClient starts an httptest server asserting that one JSON
// endpoint receives exactly wantBody, then replies with response.
func groupAdminJSONTestClient(t *testing.T, path, wantBody, response string) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != path {
			t.Errorf("unexpected request %s %s, want POST %s", r.Method, r.URL.Path, path)
		}
		if got := r.Header.Get("token"); got != groupAdminTestToken {
			t.Errorf("token header = %q, want %q", got, groupAdminTestToken)
		}
		if got := r.Header.Get("Content-Type"); !strings.HasPrefix(got, groupAdminJSONMediaPrefix) {
			t.Errorf("Content-Type = %q, want %q prefix", got, groupAdminJSONMediaPrefix)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read request body: %v", err)
		}
		if got := string(body); got != wantBody {
			t.Errorf("%s body = %s, want %s", path, got, wantBody)
		}
		writeJSONResp(w, http.StatusOK, response)
	}))
	t.Cleanup(srv.Close)

	client := newTestClient(t)
	client.BaseURL = srv.URL
	return client
}

// groupAdminNoRequestClient returns a client pointing at a server that fails
// the test when any request is made (used for local argument validation).
func groupAdminNoRequestClient(t *testing.T) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		writeJSONResp(w, http.StatusOK, groupAdminSuccessJSON)
	}))
	t.Cleanup(srv.Close)

	client := newTestClient(t)
	client.BaseURL = srv.URL
	return client
}

// assertGroupAdminAPIError asserts that err is an *APIError with the expected
// code/message and that IsSessionExpired matches.
func assertGroupAdminAPIError(t *testing.T, err error, wantCode int, wantMsg string, wantExpired bool) {
	t.Helper()
	if err == nil {
		t.Fatal("expected an error, got nil")
	}
	var apiErr *APIError
	if !asAPIError(err, &apiErr) {
		t.Fatalf("expected *APIError, got %T: %v", err, err)
	}
	if apiErr.Code != wantCode || apiErr.Msg != wantMsg {
		t.Fatalf("APIError = %+v, want Code=%d Msg=%q", apiErr, wantCode, wantMsg)
	}
	if got := IsSessionExpired(err); got != wantExpired {
		t.Fatalf("IsSessionExpired = %v, want %v", got, wantExpired)
	}
}

// ---------------------------------------------------------------------------
// protobuf fixtures

// groupAdminTestBotListResponse builds a successful BotListResponse with two
// bots. The first bot carries every field the TUI reads plus unknown fields;
// the second bot only carries the ID and name. instruction=3 and menu=4 are
// present but must be skipped by the client.
func groupAdminTestBotListResponse() []byte {
	full := []byte{}
	full = testAppendString(full, 1, "bot-1")                         // bot_id
	full = testAppendString(full, 2, "测试机器人")                         // name
	full = testAppendVarint(full, 3, 1234)                            // name_id: skipped
	full = testAppendString(full, 4, "https://img.example/bot-1.png") // avatar_url
	full = testAppendVarint(full, 5, 5678)                            // avatar_id: skipped
	full = testAppendString(full, 6, "机器人简介")                         // introduction
	full = testAppendString(full, 7, "u-bot-owner")                   // create_by: skipped
	full = testAppendVarint(full, 9, 42)                              // headcount: skipped
	full = testAppendVarint(full, 21, 21)                             // 未知字段: skipped

	minimal := []byte{}
	minimal = testAppendString(minimal, 1, "bot-2")  // bot_id
	minimal = testAppendString(minimal, 2, "第二个机器人") // name

	instruction := testAppendString(nil, 1, "指令列表: 本包不使用")
	menu := testAppendString(nil, 1, "快捷菜单: 本包不使用")

	var out []byte
	out = testAppendBytes(out, 1, testStatusBytes(1, "success"))
	out = testAppendBytes(out, 2, full)
	out = testAppendBytes(out, 2, minimal)
	out = testAppendBytes(out, 3, instruction) // 跳过
	out = testAppendBytes(out, 4, menu)        // 跳过
	out = testAppendVarint(out, 9, 9)          // 未知顶层字段: 跳过
	return out
}

// groupAdminTestInstructionsJSON is a successful instruction-list response. The
// first instruction carries every field (including a custom auth value and an
// unknown JSON field); the second one omits auth, which must decode as 0.
const groupAdminTestInstructionsJSON = `{"code":1,"data":{"instructions":[` +
	`{"botId":"bot-1","botName":"测试机器人","name":"签到","desc":"每日签到","id":123,"sort":2,"auth":3,"unknown":"ignored"},` +
	`{"botId":"bot-2","botName":"辅助机器人","name":"查询","desc":"查询数据","id":456,"sort":0}` +
	`]},"msg":"success"}`

// ---------------------------------------------------------------------------
// GroupInfo: deny_members_upload_to_group_disk (field 33)

func TestGroupAdminGroupInfoDenyMembersUploadToGroupDisk(t *testing.T) {
	cases := []struct {
		name    string
		present bool
		value   uint64
		want    bool
	}{
		{name: "enabled", present: true, value: 1, want: true},
		{name: "explicitly disabled", present: true, value: 0, want: false},
		{name: "absent means disabled", present: false, want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data := testAppendString(nil, 1, "g-2001") // group_id
			if tc.present {
				data = testAppendVarint(data, 33, tc.value) // deny_members_upload_to_group_disk
			}
			resp := testAppendBytes(nil, 1, testStatusBytes(1, "success"))
			resp = testAppendBytes(resp, 2, data)

			client := groupAdminProtoTestClient(t, "/v1/group/info",
				func(t *testing.T, body []byte) {
					if got := string(parseRequestFieldBytes(t, body, 2)); got != "g-2001" {
						t.Errorf("GroupInfoRequest.group_id = %q", got)
					}
				}, resp)

			info, err := client.GroupInfo(context.Background(), groupAdminTestToken, "g-2001")
			if err != nil {
				t.Fatalf("GroupInfo: %v", err)
			}
			if info.DenyMembersUploadToGroupDisk != tc.want {
				t.Fatalf("DenyMembersUploadToGroupDisk = %v, want %v",
					info.DenyMembersUploadToGroupDisk, tc.want)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// EditGroup

func TestGroupAdminEditGroup(t *testing.T) {
	edit := GroupEdit{
		GroupID:          "  g-2001  ", // 首尾空白必须被去掉
		Name:             "新群名",
		Introduction:     "新的群简介",
		AvatarURL:        "https://img.example/g-new.png",
		DirectJoin:       true,
		HistoryMsg:       true,
		CategoryName:     "技术-IT/互联网",
		CategoryID:       22,
		Private:          true,
		HideGroupMembers: true,
	}

	client := groupAdminProtoTestClient(t, "/v1/group/edit-group",
		func(t *testing.T, body []byte) {
			stringFields := []struct {
				field protowire.Number
				want  string
			}{
				{editGroupRequestGroupIDField, "g-2001"},
				{editGroupRequestNameField, "新群名"},
				{editGroupRequestIntroductionField, "新的群简介"},
				{editGroupRequestAvatarURLField, "https://img.example/g-new.png"},
				{editGroupRequestCategoryNameField, "技术-IT/互联网"},
			}
			for _, c := range stringFields {
				if got := string(parseRequestFieldBytes(t, body, c.field)); got != c.want {
					t.Errorf("EditGroupRequest field %d = %q, want %q", c.field, got, c.want)
				}
			}
			boolFields := []struct {
				field protowire.Number
				name  string
			}{
				{editGroupRequestDirectJoinField, "direct_join"},
				{editGroupRequestHistoryMsgField, "history_msg"},
				{editGroupRequestPrivateField, "private"},
				{editGroupRequestHideGroupMembersField, "hide_group_members"},
			}
			for _, c := range boolFields {
				if got := parseRequestFieldVarint(t, body, c.field); got != 1 {
					t.Errorf("EditGroupRequest.%s = %d, want 1", c.name, got)
				}
			}
			if got := parseRequestFieldVarint(t, body, editGroupRequestCategoryIDField); got != 22 {
				t.Errorf("EditGroupRequest.category_id = %d, want 22", got)
			}
		}, testStatusResponse(1, "success"))

	if err := client.EditGroup(context.Background(), groupAdminTestToken, edit); err != nil {
		t.Fatalf("EditGroup: %v", err)
	}
}

// A zero-valued GroupEdit encodes only the group ID: proto3 default values are
// the same as omitted fields, which is what the overwrite semantics need.
func TestGroupAdminEditGroupOmitsZeroValues(t *testing.T) {
	want := testAppendString(nil, editGroupRequestGroupIDField, "g-2001")
	client := groupAdminProtoTestClient(t, "/v1/group/edit-group",
		func(t *testing.T, body []byte) {
			if !bytes.Equal(body, want) {
				t.Fatalf("EditGroupRequest body = %x, want only group_id (%x)", body, want)
			}
		}, testStatusResponse(1, "success"))

	if err := client.EditGroup(context.Background(), groupAdminTestToken,
		GroupEdit{GroupID: "g-2001"}); err != nil {
		t.Fatalf("EditGroup: %v", err)
	}
}

func TestGroupAdminEditGroupStatusError(t *testing.T) {
	cases := []struct {
		name        string
		code        int32
		msg         string
		wantExpired bool
	}{
		{name: "expired session", code: 2, msg: "未登录，请登录", wantExpired: true},
		{
			name: "no permission",
			code: -1,
			msg:  "您无权操作此群聊，请联系群主或者管理员",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := groupAdminProtoTestClient(t, "/v1/group/edit-group", nil,
				testStatusResponse(tc.code, tc.msg))
			err := client.EditGroup(context.Background(), groupAdminTestToken,
				GroupEdit{GroupID: "g-2001", Name: "新群名"})
			assertGroupAdminAPIError(t, err, int(tc.code), tc.msg, tc.wantExpired)
		})
	}
}

// ---------------------------------------------------------------------------
// DismissGroup

func TestGroupAdminDismissGroup(t *testing.T) {
	want := testAppendString(nil, dismissGroupRequestGroupIDField, "g-2001")
	client := groupAdminProtoTestClient(t, "/v1/group/dismiss-group",
		func(t *testing.T, body []byte) {
			if !bytes.Equal(body, want) {
				t.Fatalf("DismissGroupRequest body = %x, want %x", body, want)
			}
		}, testStatusResponse(1, "success"))

	if err := client.DismissGroup(context.Background(), groupAdminTestToken, " g-2001 "); err != nil {
		t.Fatalf("DismissGroup: %v", err)
	}
}

func TestGroupAdminDismissGroupStatusError(t *testing.T) {
	client := groupAdminProtoTestClient(t, "/v1/group/dismiss-group", nil,
		testStatusResponse(2, "未登录，请登录"))
	err := client.DismissGroup(context.Background(), groupAdminTestToken, "g-2001")
	assertGroupAdminAPIError(t, err, 2, "未登录，请登录", true)
}

// ---------------------------------------------------------------------------
// GroupBots

func TestGroupAdminGroupBots(t *testing.T) {
	want := testAppendString(nil, botListRequestGroupIDField, "g-2001")
	client := groupAdminProtoTestClient(t, "/v1/group/bot-list",
		func(t *testing.T, body []byte) {
			if !bytes.Equal(body, want) {
				t.Fatalf("BotListRequest body = %x, want %x", body, want)
			}
		}, groupAdminTestBotListResponse())

	bots, err := client.GroupBots(context.Background(), groupAdminTestToken, " g-2001 ")
	if err != nil {
		t.Fatalf("GroupBots: %v", err)
	}
	if len(bots) != 2 {
		t.Fatalf("bots = %d, want 2", len(bots))
	}
	wantFirst := GroupBot{
		BotID:        "bot-1",
		Name:         "测试机器人",
		AvatarURL:    "https://img.example/bot-1.png",
		Introduction: "机器人简介",
	}
	if bots[0] != wantFirst {
		t.Fatalf("bots[0] = %+v, want %+v", bots[0], wantFirst)
	}
	wantSecond := GroupBot{BotID: "bot-2", Name: "第二个机器人"}
	if bots[1] != wantSecond {
		t.Fatalf("bots[1] = %+v, want %+v", bots[1], wantSecond)
	}
}

func TestGroupAdminGroupBotsStatusError(t *testing.T) {
	cases := []struct {
		name        string
		code        int32
		msg         string
		wantExpired bool
	}{
		{name: "expired session", code: 2, msg: "未登录，请登录", wantExpired: true},
		{name: "no permission", code: -1, msg: "您无权查看群内机器人"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := groupAdminProtoTestClient(t, "/v1/group/bot-list", nil,
				testStatusResponse(tc.code, tc.msg))
			bots, err := client.GroupBots(context.Background(), groupAdminTestToken, "g-2001")
			if bots != nil {
				t.Fatalf("bots = %+v, want nil", bots)
			}
			assertGroupAdminAPIError(t, err, int(tc.code), tc.msg, tc.wantExpired)
		})
	}
}

// ---------------------------------------------------------------------------
// group settings (JSON)

func TestGroupAdminSetGroupMsgTypeLimit(t *testing.T) {
	cases := []struct {
		name     string
		types    []string
		wantBody string
	}{
		{
			name:     "multiple types keep the given order",
			types:    []string{"text", "image", "markdown"},
			wantBody: `{"groupId":"g-2001","type":"text,image,markdown"}`,
		},
		{
			name:     "non sequential types keep the given order",
			types:    []string{"expression", "image", "audio"},
			wantBody: `{"groupId":"g-2001","type":"expression,image,audio"}`,
		},
		{
			name:     "blank entries are dropped",
			types:    []string{" text ", "", "  ", "video"},
			wantBody: `{"groupId":"g-2001","type":"text,video"}`,
		},
		{
			name:     "nil means empty string",
			types:    nil,
			wantBody: `{"groupId":"g-2001","type":""}`,
		},
		{
			name:     "empty slice means empty string",
			types:    []string{},
			wantBody: `{"groupId":"g-2001","type":""}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := groupAdminJSONTestClient(t, "/v1/group/msg-type-limit",
				tc.wantBody, groupAdminSuccessJSON)
			if err := client.SetGroupMsgTypeLimit(context.Background(),
				groupAdminTestToken, " g-2001 ", tc.types); err != nil {
				t.Fatalf("SetGroupMsgTypeLimit: %v", err)
			}
		})
	}
}

func TestGroupAdminSetGroupAutoDeleteMessage(t *testing.T) {
	cases := []struct {
		name     string
		seconds  int64
		wantBody string
	}{
		{
			name:     "two months",
			seconds:  90,
			wantBody: `{"groupId":"g-2001","autoDeleteMessage":90}`,
		},
		{
			name:     "never delete",
			seconds:  0,
			wantBody: `{"groupId":"g-2001","autoDeleteMessage":0}`,
		},
		{
			name:     "two years",
			seconds:  730,
			wantBody: `{"groupId":"g-2001","autoDeleteMessage":730}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := groupAdminJSONTestClient(t, "/v1/group/edit-auto-delete-message",
				tc.wantBody, groupAdminSuccessJSON)
			if err := client.SetGroupAutoDeleteMessage(context.Background(),
				groupAdminTestToken, "g-2001", tc.seconds); err != nil {
				t.Fatalf("SetGroupAutoDeleteMessage: %v", err)
			}
		})
	}
}

func TestGroupAdminSetGroupStopMemberUpload(t *testing.T) {
	cases := []struct {
		name     string
		stop     bool
		wantBody string
	}{
		{
			name:     "stop is enabled",
			stop:     true,
			wantBody: `{"groupId":"g-2001","stopMemberUploadGroupFile":1}`,
		},
		{
			name:     "stop is disabled",
			stop:     false,
			wantBody: `{"groupId":"g-2001","stopMemberUploadGroupFile":0}`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := groupAdminJSONTestClient(t, "/v1/group/edit-stop-member-upload-group-file",
				tc.wantBody, groupAdminSuccessJSON)
			if err := client.SetGroupStopMemberUpload(context.Background(),
				groupAdminTestToken, "g-2001", tc.stop); err != nil {
				t.Fatalf("SetGroupStopMemberUpload: %v", err)
			}
		})
	}
}

func TestGroupAdminSetGroupMyNickname(t *testing.T) {
	client := groupAdminJSONTestClient(t, "/v1/group/edit-my-group-nickname",
		`{"groupId":"g-2001","nickname":"新群昵称"}`, groupAdminSuccessJSON)
	if err := client.SetGroupMyNickname(context.Background(),
		groupAdminTestToken, " g-2001 ", "  新群昵称  "); err != nil {
		t.Fatalf("SetGroupMyNickname: %v", err)
	}
}

func TestGroupAdminSetGroupKeyword(t *testing.T) {
	client := groupAdminJSONTestClient(t, "/v1/group/edit-group-keyword",
		`{"groupId":"g-2001","keyword":"云湖口令"}`, groupAdminSuccessJSON)
	if err := client.SetGroupKeyword(context.Background(),
		groupAdminTestToken, "g-2001", " 云湖口令 "); err != nil {
		t.Fatalf("SetGroupKeyword: %v", err)
	}
}

// ---------------------------------------------------------------------------
// GroupInstructions

func TestGroupAdminGroupInstructions(t *testing.T) {
	client := groupAdminJSONTestClient(t, "/v1/group/instruction-list",
		`{"groupId":"g-2001"}`, groupAdminTestInstructionsJSON)

	instructions, err := client.GroupInstructions(context.Background(),
		groupAdminTestToken, " g-2001 ")
	if err != nil {
		t.Fatalf("GroupInstructions: %v", err)
	}
	if len(instructions) != 2 {
		t.Fatalf("instructions = %d, want 2", len(instructions))
	}
	wantFirst := GroupInstruction{
		ID:      123,
		BotID:   "bot-1",
		BotName: "测试机器人",
		Name:    "签到",
		Desc:    "每日签到",
		Sort:    2,
		Auth:    3,
	}
	if instructions[0] != wantFirst {
		t.Fatalf("instructions[0] = %+v, want %+v", instructions[0], wantFirst)
	}
	// Missing auth must decode as 0 (所有人可用).
	wantSecond := GroupInstruction{
		ID:      456,
		BotID:   "bot-2",
		BotName: "辅助机器人",
		Name:    "查询",
		Desc:    "查询数据",
		Sort:    0,
		Auth:    0,
	}
	if instructions[1] != wantSecond {
		t.Fatalf("instructions[1] = %+v, want %+v", instructions[1], wantSecond)
	}
}

func TestGroupAdminGroupInstructionsEmptyData(t *testing.T) {
	cases := []struct {
		name     string
		response string
		wantLen  int
	}{
		{name: "missing data", response: `{"code":1,"msg":"success"}`, wantLen: 0},
		{
			name:     "empty instructions",
			response: `{"code":1,"data":{"instructions":[]},"msg":"success"}`,
			wantLen:  0,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := groupAdminJSONTestClient(t, "/v1/group/instruction-list",
				`{"groupId":"g-2001"}`, tc.response)
			instructions, err := client.GroupInstructions(context.Background(),
				groupAdminTestToken, "g-2001")
			if err != nil {
				t.Fatalf("GroupInstructions: %v", err)
			}
			if len(instructions) != tc.wantLen {
				t.Fatalf("instructions = %d, want %d", len(instructions), tc.wantLen)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// group bot permissions

// The request body of group-permission-get is not documented upstream; the
// client sends {"groupId","botId"}, mirroring group-permission-edit.
func TestGroupAdminGroupBotPermissions(t *testing.T) {
	client := groupAdminJSONTestClient(t, "/v1/bot/group-permission-get",
		`{"groupId":"g-2001","botId":"bot-1"}`,
		`{"code":1,"data":{"allowEditGroupInfo":1,"allowGagMember":0,`+
			`"allowRemoveMember":1,"allowGroupTagManage":1},"msg":"success"}`)

	perms, err := client.GroupBotPermissions(context.Background(),
		groupAdminTestToken, " g-2001 ", " bot-1 ")
	if err != nil {
		t.Fatalf("GroupBotPermissions: %v", err)
	}
	want := GroupBotPermissions{
		AllowEditGroupInfo:  true,
		AllowGagMember:      false,
		AllowRemoveMember:   true,
		AllowGroupTagManage: true,
	}
	if perms != want {
		t.Fatalf("GroupBotPermissions = %+v, want %+v", perms, want)
	}
}

func TestGroupAdminGroupBotPermissionsEmptyData(t *testing.T) {
	client := groupAdminJSONTestClient(t, "/v1/bot/group-permission-get",
		`{"groupId":"g-2001","botId":"bot-1"}`, `{"code":1,"msg":"success"}`)
	perms, err := client.GroupBotPermissions(context.Background(),
		groupAdminTestToken, "g-2001", "bot-1")
	if err != nil {
		t.Fatalf("GroupBotPermissions: %v", err)
	}
	if perms != (GroupBotPermissions{}) {
		t.Fatalf("GroupBotPermissions = %+v, want all false", perms)
	}
}

func TestGroupAdminEditGroupBotPermissions(t *testing.T) {
	client := groupAdminJSONTestClient(t, "/v1/bot/group-permission-edit",
		`{"botId":"bot-1","groupId":"g-2001","allowEditGroupInfo":1,`+
			`"allowGagMember":0,"allowRemoveMember":1,"allowGroupTagManage":1}`,
		groupAdminSuccessJSON)
	perms := GroupBotPermissions{
		AllowEditGroupInfo:  true,
		AllowGagMember:      false,
		AllowRemoveMember:   true,
		AllowGroupTagManage: true,
	}
	if err := client.EditGroupBotPermissions(context.Background(),
		groupAdminTestToken, " g-2001 ", " bot-1 ", perms); err != nil {
		t.Fatalf("EditGroupBotPermissions: %v", err)
	}
}

// ---------------------------------------------------------------------------
// RemoveGroupBot

func TestGroupAdminRemoveGroupBot(t *testing.T) {
	client := groupAdminJSONTestClient(t, "/v1/group/remove-bot",
		`{"groupId":"g-2001","botId":"bot-1"}`, groupAdminSuccessJSON)
	if err := client.RemoveGroupBot(context.Background(),
		groupAdminTestToken, " g-2001 ", " bot-1 "); err != nil {
		t.Fatalf("RemoveGroupBot: %v", err)
	}
}

func TestGroupAdminTransferGroupOwner(t *testing.T) {
	client := groupAdminJSONTestClient(t, "/v1/group/transfer-group",
		`{"groupId":"g-2001","userId":"u-100"}`, groupAdminSuccessJSON)
	if err := client.TransferGroupOwner(context.Background(),
		groupAdminTestToken, " g-2001 ", " u-100 "); err != nil {
		t.Fatalf("TransferGroupOwner: %v", err)
	}
}

// ---------------------------------------------------------------------------
// API / JSON failures

func TestGroupAdminJSONAPIError(t *testing.T) {
	cases := []struct {
		name        string
		path        string
		wantBody    string
		response    string
		wantCode    int
		wantMsg     string
		wantExpired bool
		call        func(context.Context, *Client) error
	}{
		{
			name:     "business error",
			path:     "/v1/group/edit-group-keyword",
			wantBody: `{"groupId":"g-2001","keyword":"新口令"}`,
			response: `{"code":-9,"msg":"您无权操作此群聊，请联系群主或者管理员"}`,
			wantCode: -9,
			wantMsg:  "您无权操作此群聊，请联系群主或者管理员",
			call: func(ctx context.Context, c *Client) error {
				return c.SetGroupKeyword(ctx, groupAdminTestToken, "g-2001", "新口令")
			},
		},
		{
			name:        "expired session",
			path:        "/v1/group/msg-type-limit",
			wantBody:    `{"groupId":"g-2001","type":"text"}`,
			response:    `{"code":-101,"msg":"未登录"}`,
			wantCode:    -101,
			wantMsg:     "未登录",
			wantExpired: true,
			call: func(ctx context.Context, c *Client) error {
				return c.SetGroupMsgTypeLimit(ctx, groupAdminTestToken, "g-2001", []string{"text"})
			},
		},
		{
			name:     "transfer owner without permission",
			path:     "/v1/group/transfer-group",
			wantBody: `{"groupId":"g-2001","userId":"u-100"}`,
			response: `{"code":-1,"msg":"您无权操作此群聊，请联系群主"}`,
			wantCode: -1,
			wantMsg:  "您无权操作此群聊，请联系群主",
			call: func(ctx context.Context, c *Client) error {
				return c.TransferGroupOwner(ctx, groupAdminTestToken, "g-2001", "u-100")
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := groupAdminJSONTestClient(t, tc.path, tc.wantBody, tc.response)
			err := tc.call(context.Background(), client)
			assertGroupAdminAPIError(t, err, tc.wantCode, tc.wantMsg, tc.wantExpired)
		})
	}
}

func TestGroupAdminJSONParseError(t *testing.T) {
	cases := []struct {
		name     string
		path     string
		wantBody string
		response string
		want     string
		call     func(context.Context, *Client) error
	}{
		{
			name:     "instructions data is not a list",
			path:     "/v1/group/instruction-list",
			wantBody: `{"groupId":"g-2001"}`,
			response: `{"code":1,"data":{"instructions":"oops"},"msg":"success"}`,
			want:     "解析群指令列表失败",
			call: func(ctx context.Context, c *Client) error {
				_, err := c.GroupInstructions(ctx, groupAdminTestToken, "g-2001")
				return err
			},
		},
		{
			name:     "permissions data has a wrong type",
			path:     "/v1/bot/group-permission-get",
			wantBody: `{"groupId":"g-2001","botId":"bot-1"}`,
			response: `{"code":1,"data":{"allowEditGroupInfo":"oops"},"msg":"success"}`,
			want:     "解析群机器人权限失败",
			call: func(ctx context.Context, c *Client) error {
				_, err := c.GroupBotPermissions(ctx, groupAdminTestToken, "g-2001", "bot-1")
				return err
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := groupAdminJSONTestClient(t, tc.path, tc.wantBody, tc.response)
			err := tc.call(context.Background(), client)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want substring %q", err, tc.want)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// malformed protobuf responses

func TestGroupAdminMalformedProto(t *testing.T) {
	success := testStatusBytes(1, "success")
	truncatedBot := testAppendBytes(nil, 1, success)
	truncatedBot = append(truncatedBot, 0x12, 0x05, 0x08) // bot: length 5, one byte

	cases := []struct {
		name    string
		path    string
		payload []byte
		want    string
		call    func(context.Context, *Client) error
	}{
		{
			name: "edit group: empty body",
			path: "/v1/group/edit-group",
			want: "解析编辑群资料结果失败",
			call: func(ctx context.Context, c *Client) error {
				return c.EditGroup(ctx, groupAdminTestToken, GroupEdit{GroupID: "g-2001"})
			},
		},
		{
			name:    "edit group: invalid tag",
			path:    "/v1/group/edit-group",
			payload: []byte{0x00},
			want:    "解析编辑群资料结果失败",
			call: func(ctx context.Context, c *Client) error {
				return c.EditGroup(ctx, groupAdminTestToken, GroupEdit{GroupID: "g-2001"})
			},
		},
		{
			name:    "edit group: truncated status",
			path:    "/v1/group/edit-group",
			payload: []byte{0x0a, 0x05, 0x08},
			want:    "解析编辑群资料结果失败",
			call: func(ctx context.Context, c *Client) error {
				return c.EditGroup(ctx, groupAdminTestToken, GroupEdit{GroupID: "g-2001"})
			},
		},
		{
			name: "dismiss group: empty body",
			path: "/v1/group/dismiss-group",
			want: "解析解散群聊结果失败",
			call: func(ctx context.Context, c *Client) error {
				return c.DismissGroup(ctx, groupAdminTestToken, "g-2001")
			},
		},
		{
			name: "bot list: empty body",
			path: "/v1/group/bot-list",
			want: "解析群机器人列表失败",
			call: func(ctx context.Context, c *Client) error {
				_, err := c.GroupBots(ctx, groupAdminTestToken, "g-2001")
				return err
			},
		},
		{
			name:    "bot list: invalid tag",
			path:    "/v1/group/bot-list",
			payload: []byte{0x00},
			want:    "解析群机器人列表失败",
			call: func(ctx context.Context, c *Client) error {
				_, err := c.GroupBots(ctx, groupAdminTestToken, "g-2001")
				return err
			},
		},
		{
			name:    "bot list: truncated bot",
			path:    "/v1/group/bot-list",
			payload: truncatedBot,
			want:    "解析群机器人列表失败",
			call: func(ctx context.Context, c *Client) error {
				_, err := c.GroupBots(ctx, groupAdminTestToken, "g-2001")
				return err
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := groupAdminProtoTestClient(t, tc.path, nil, tc.payload)
			err := tc.call(context.Background(), client)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want substring %q", err, tc.want)
			}
			if !errors.Is(err, errDecodeGroupAdmin) {
				t.Fatalf("err = %v, want wrapped errDecodeGroupAdmin", err)
			}
		})
	}
}

// ---------------------------------------------------------------------------
// local argument validation (no HTTP request may be issued)

func TestGroupAdminValidation(t *testing.T) {
	cases := []struct {
		name string
		call func(context.Context, *Client) error
		want string
	}{
		{
			name: "edit group empty group id",
			call: func(ctx context.Context, c *Client) error {
				return c.EditGroup(ctx, groupAdminTestToken, GroupEdit{Name: "新群名"})
			},
			want: "群聊 ID 不能为空",
		},
		{
			name: "msg type limit empty group id",
			call: func(ctx context.Context, c *Client) error {
				return c.SetGroupMsgTypeLimit(ctx, groupAdminTestToken, "  ", []string{"text"})
			},
			want: "群聊 ID 不能为空",
		},
		{
			name: "auto delete empty group id",
			call: func(ctx context.Context, c *Client) error {
				return c.SetGroupAutoDeleteMessage(ctx, groupAdminTestToken, "", 90)
			},
			want: "群聊 ID 不能为空",
		},
		{
			name: "stop member upload empty group id",
			call: func(ctx context.Context, c *Client) error {
				return c.SetGroupStopMemberUpload(ctx, groupAdminTestToken, "", true)
			},
			want: "群聊 ID 不能为空",
		},
		{
			name: "my nickname empty group id",
			call: func(ctx context.Context, c *Client) error {
				return c.SetGroupMyNickname(ctx, groupAdminTestToken, "", "昵称")
			},
			want: "群聊 ID 不能为空",
		},
		{
			name: "keyword empty group id",
			call: func(ctx context.Context, c *Client) error {
				return c.SetGroupKeyword(ctx, groupAdminTestToken, "", "口令")
			},
			want: "群聊 ID 不能为空",
		},
		{
			name: "dismiss empty group id",
			call: func(ctx context.Context, c *Client) error {
				return c.DismissGroup(ctx, groupAdminTestToken, "")
			},
			want: "群聊 ID 不能为空",
		},
		{
			name: "bots empty group id",
			call: func(ctx context.Context, c *Client) error {
				_, err := c.GroupBots(ctx, groupAdminTestToken, "")
				return err
			},
			want: "群聊 ID 不能为空",
		},
		{
			name: "instructions empty group id",
			call: func(ctx context.Context, c *Client) error {
				_, err := c.GroupInstructions(ctx, groupAdminTestToken, "   ")
				return err
			},
			want: "群聊 ID 不能为空",
		},
		{
			name: "bot permissions empty group id",
			call: func(ctx context.Context, c *Client) error {
				_, err := c.GroupBotPermissions(ctx, groupAdminTestToken, "", "bot-1")
				return err
			},
			want: "群聊 ID 不能为空",
		},
		{
			name: "bot permissions empty bot id",
			call: func(ctx context.Context, c *Client) error {
				_, err := c.GroupBotPermissions(ctx, groupAdminTestToken, "g-2001", "  ")
				return err
			},
			want: "机器人 ID 不能为空",
		},
		{
			name: "edit bot permissions empty group id",
			call: func(ctx context.Context, c *Client) error {
				return c.EditGroupBotPermissions(ctx, groupAdminTestToken, "", "bot-1",
					GroupBotPermissions{})
			},
			want: "群聊 ID 不能为空",
		},
		{
			name: "edit bot permissions empty bot id",
			call: func(ctx context.Context, c *Client) error {
				return c.EditGroupBotPermissions(ctx, groupAdminTestToken, "g-2001", "",
					GroupBotPermissions{})
			},
			want: "机器人 ID 不能为空",
		},
		{
			name: "remove bot empty group id",
			call: func(ctx context.Context, c *Client) error {
				return c.RemoveGroupBot(ctx, groupAdminTestToken, "", "bot-1")
			},
			want: "群聊 ID 不能为空",
		},
		{
			name: "remove bot empty bot id",
			call: func(ctx context.Context, c *Client) error {
				return c.RemoveGroupBot(ctx, groupAdminTestToken, "g-2001", "  ")
			},
			want: "机器人 ID 不能为空",
		},
		{
			name: "transfer group owner empty user id",
			call: func(ctx context.Context, c *Client) error {
				return c.TransferGroupOwner(ctx, groupAdminTestToken, "g-2001", "  ")
			},
			want: "用户 ID 不能为空",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := groupAdminNoRequestClient(t)
			err := tc.call(context.Background(), client)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want substring %q", err, tc.want)
			}
		})
	}
}
