package api

// 群管理 API：编辑群资料、群设置（消息类型限制 / 消息自动销毁时间 / 禁止成员
// 上传群云盘 / 我的群昵称 / 群口令 / 解散群聊）以及群机器人与群指令（机器人
// 列表、指令列表、机器人权限）。
//
// Endpoints:
//
//	POST /v1/group/edit-group                          编辑群资料（覆盖式） (protobuf)
//	POST /v1/group/msg-type-limit                      设置消息类型限制     (JSON)
//	POST /v1/group/edit-auto-delete-message            设置消息自动销毁时间 (JSON)
//	POST /v1/group/edit-stop-member-upload-group-file  禁止成员上传群云盘   (JSON)
//	POST /v1/group/edit-my-group-nickname              设置我的群昵称       (JSON)
//	POST /v1/group/edit-group-keyword                  设置群口令           (JSON)
//	POST /v1/group/dismiss-group                       解散群聊             (protobuf)
//	POST /v1/group/bot-list                            获取群机器人列表     (protobuf)
//	POST /v1/group/instruction-list                    获取群指令列表       (JSON)
//	POST /v1/bot/group-permission-get                  获取群机器人权限     (JSON)
//	POST /v1/bot/group-permission-edit                 修改群机器人权限     (JSON)
//	POST /v1/group/remove-bot                          移除群内机器人       (JSON)
//
// 参考 ../yhchatAPI/src/api/v1/group.md、bot.md 与 src/full.proto。请求头 token
// 由 postJSON / postProto 统一设置；服务端返回的失败通过 *APIError 暴露，因此
// IsSessionExpired 对 protobuf 与 JSON 两种响应都有效。
//
// 文档未明确的两处按官方接口的定位字段与客户端 UI 处理（见各方法注释）：
//   - POST /v1/bot/group-permission-get 没有文档化的请求体，这里发送
//     {"groupId":"...","botId":"..."}；
//   - 官方客户端 UI 的群机器人权限还有第 5 个开关，接口文档只定义了
//     GroupBotPermissions 的 4 个字段，未文档化的开关不纳入本包（TUI 只展示
//     这 4 项）。

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
)

// GroupEdit 是编辑群资料（POST /v1/group/edit-group）的完整请求内容。
//
// 该接口是覆盖式编辑而不是合并：调用方必须先通过 GroupInfo 取到当前值，把
// 要保留的字段原样填入，再修改需要变化的字段。零值字段按 protobuf 默认值处理
// （空字符串 / false / 0），编码时只发送非零字段，与 proto3 生成的编码器一致。
type GroupEdit struct {
	GroupID          string // group_id=2, 目标群聊 ID
	Name             string // name=3, 群聊名称
	Introduction     string // introduction=4, 群聊简介
	AvatarURL        string // avatar_url=5, 群聊头像 URL
	DirectJoin       bool   // direct_join=6, 进群免审核
	HistoryMsg       bool   // history_msg=7, 新成员可查看历史消息
	CategoryName     string // category_name=8, 分类名
	CategoryID       uint64 // category_id=9, 分类 ID
	Private          bool   // private=10, 是否私有群
	HideGroupMembers bool   // hide_group_members=11, 是否隐藏群成员
}

// GroupBot 是群机器人列表中的一个机器人（BotListResponse.bot）。
type GroupBot struct {
	BotID        string // bot_id=1
	Name         string // name=2
	AvatarURL    string // avatar_url=4
	Introduction string // introduction=6
}

// GroupInstruction 是群指令列表中的一条指令（POST /v1/group/instruction-list）。
type GroupInstruction struct {
	ID      int64  // id, 指令 ID
	BotID   string // botId, 机器人 ID
	BotName string // botName, 机器人名称
	Name    string // name, 指令名称
	Desc    string // desc, 指令简介
	Sort    int64  // sort, 排序相关（文档未说明具体含义，原样返回）
	Auth    int32  // auth, 可用状态: 0 所有人可用, 1 所有人禁用, 2 群主可用, 3 群主管理员可用
}

// GroupBotPermissions 是机器人在群内的权限开关（group-permission-get/edit）。
// 接口用 0/1 表示，本结构转换成 bool 方便 TUI 直接绑定开关。
type GroupBotPermissions struct {
	AllowEditGroupInfo  bool // allowEditGroupInfo, 允许编辑群信息
	AllowGagMember      bool // allowGagMember, 允许禁言用户
	AllowRemoveMember   bool // allowRemoveMember, 允许移除用户
	AllowGroupTagManage bool // allowGroupTagManage, 允许管理群标签
}

// EditGroup 覆盖式编辑群资料（仅群主/管理员可用）。
//
// 文档明确该接口覆盖原有设置而不是合并，因此调用方应传入完整的 GroupEdit
// （通常由 GroupInfo 的当前值构造）。请求体为 protobuf EditGroupRequest，响应
// 为 StatusResponse；status.Code != 1 时返回 *APIError。
//
// Endpoint: POST /v1/group/edit-group (protobuf)。
func (c *Client) EditGroup(ctx context.Context, token string, edit GroupEdit) error {
	groupID, err := requireGroupAdminGroupID(edit.GroupID)
	if err != nil {
		return err
	}
	edit.GroupID = groupID
	raw, err := c.postProto(ctx, "/v1/group/edit-group", token, encodeEditGroupRequest(edit))
	if err != nil {
		return err
	}
	status, err := decodeGroupAdminStatusResponse(raw)
	if err != nil {
		return fmt.Errorf("解析编辑群资料结果失败: %w", err)
	}
	if status.Code != 1 {
		return &APIError{Code: int(status.Code), Msg: status.Msg}
	}
	return nil
}

// SetGroupMsgTypeLimit 设置群内被限制（禁止发送）的消息类型。
//
// types 使用消息类型名：text 文本、image 图片、markdown MARKDOWN、file 文件、
// post 帖子、expression 表情、html HTML、video 视频、audio 语音、liveAudio
// 语音通话（官方客户端与社区 SDK 均按名称传参）。按给定顺序用逗号拼接后发送；
// 空列表发送空字符串，表示不限制任何消息类型。
//
// Endpoint: POST /v1/group/msg-type-limit (JSON {groupId, type})。
func (c *Client) SetGroupMsgTypeLimit(ctx context.Context, token, groupID string, types []string) error {
	groupID, err := requireGroupAdminGroupID(groupID)
	if err != nil {
		return err
	}
	_, err = c.postJSON(ctx, "/v1/group/msg-type-limit", token, setGroupMsgTypeLimitRequest{
		GroupID: groupID,
		Type:    formatGroupMsgTypes(types),
	})
	return err
}

// setGroupMsgTypeLimitRequest 是 POST /v1/group/msg-type-limit 的请求体。
type setGroupMsgTypeLimitRequest struct {
	GroupID string `json:"groupId"`
	Type    string `json:"type"` // 逗号分隔的消息类型名，例如 "text,image"
}

// formatGroupMsgTypes 把消息类型名按顺序拼成 "text,image" 形式的字符串；空列表
// 或全为空白时返回空字符串（表示不限制类型）。
func formatGroupMsgTypes(types []string) string {
	parts := make([]string, 0, len(types))
	for _, typ := range types {
		if trimmed := strings.TrimSpace(typ); trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	return strings.Join(parts, ",")
}

// SetGroupAutoDeleteMessage 设置群消息自动销毁时间（仅群主可用）。
//
// 文档只列出合法取值 0（永久不删除）、90（约 2 个月）、365（约 1 年）、730
// （约 2 年），没有写明单位，这里原样透传、不做本地校验，由服务端裁决。
//
// Endpoint: POST /v1/group/edit-auto-delete-message
// (JSON {groupId, autoDeleteMessage})。
func (c *Client) SetGroupAutoDeleteMessage(ctx context.Context, token, groupID string, seconds int64) error {
	groupID, err := requireGroupAdminGroupID(groupID)
	if err != nil {
		return err
	}
	_, err = c.postJSON(ctx, "/v1/group/edit-auto-delete-message", token, setGroupAutoDeleteMessageRequest{
		GroupID:           groupID,
		AutoDeleteMessage: seconds,
	})
	return err
}

// setGroupAutoDeleteMessageRequest 是 POST /v1/group/edit-auto-delete-message
// 的请求体。
type setGroupAutoDeleteMessageRequest struct {
	GroupID           string `json:"groupId"`
	AutoDeleteMessage int64  `json:"autoDeleteMessage"`
}

// SetGroupStopMemberUpload 设置是否禁止群成员上传文件到群云盘（仅群主可用）。
//
// stop 为 true 时发送 1（禁止），false 时发送 0（允许）。
//
// Endpoint: POST /v1/group/edit-stop-member-upload-group-file
// (JSON {groupId, stopMemberUploadGroupFile})。
func (c *Client) SetGroupStopMemberUpload(ctx context.Context, token, groupID string, stop bool) error {
	groupID, err := requireGroupAdminGroupID(groupID)
	if err != nil {
		return err
	}
	_, err = c.postJSON(ctx, "/v1/group/edit-stop-member-upload-group-file", token, setGroupStopMemberUploadRequest{
		GroupID:                   groupID,
		StopMemberUploadGroupFile: boolToInt32(stop),
	})
	return err
}

// setGroupStopMemberUploadRequest 是
// POST /v1/group/edit-stop-member-upload-group-file 的请求体。
type setGroupStopMemberUploadRequest struct {
	GroupID                   string `json:"groupId"`
	StopMemberUploadGroupFile int32  `json:"stopMemberUploadGroupFile"` // 0 关闭 / 1 开启
}

// SetGroupMyNickname 设置我在该群内的群昵称（群内成员均可调用）。
//
// Endpoint: POST /v1/group/edit-my-group-nickname (JSON {groupId, nickname})。
func (c *Client) SetGroupMyNickname(ctx context.Context, token, groupID, nickname string) error {
	groupID, err := requireGroupAdminGroupID(groupID)
	if err != nil {
		return err
	}
	_, err = c.postJSON(ctx, "/v1/group/edit-my-group-nickname", token, setGroupMyNicknameRequest{
		GroupID:  groupID,
		Nickname: strings.TrimSpace(nickname),
	})
	return err
}

// setGroupMyNicknameRequest 是 POST /v1/group/edit-my-group-nickname 的请求体。
type setGroupMyNicknameRequest struct {
	GroupID  string `json:"groupId"`
	Nickname string `json:"nickname"`
}

// SetGroupKeyword 设置群口令（需要 VIP 用户且为群主）。
//
// Endpoint: POST /v1/group/edit-group-keyword (JSON {groupId, keyword})。
func (c *Client) SetGroupKeyword(ctx context.Context, token, groupID, keyword string) error {
	groupID, err := requireGroupAdminGroupID(groupID)
	if err != nil {
		return err
	}
	_, err = c.postJSON(ctx, "/v1/group/edit-group-keyword", token, setGroupKeywordRequest{
		GroupID: groupID,
		Keyword: strings.TrimSpace(keyword),
	})
	return err
}

// setGroupKeywordRequest 是 POST /v1/group/edit-group-keyword 的请求体。
type setGroupKeywordRequest struct {
	GroupID string `json:"groupId"`
	Keyword string `json:"keyword"`
}

// DismissGroup 解散群聊（仅群主可用），成功后群聊在服务端不可恢复。
//
// Endpoint: POST /v1/group/dismiss-group
// (protobuf DismissGroupRequest{group_id=2}, 响应 StatusResponse)。
func (c *Client) DismissGroup(ctx context.Context, token, groupID string) error {
	groupID, err := requireGroupAdminGroupID(groupID)
	if err != nil {
		return err
	}
	raw, err := c.postProto(ctx, "/v1/group/dismiss-group", token, encodeDismissGroupRequest(groupID))
	if err != nil {
		return err
	}
	status, err := decodeGroupAdminStatusResponse(raw)
	if err != nil {
		return fmt.Errorf("解析解散群聊结果失败: %w", err)
	}
	if status.Code != 1 {
		return &APIError{Code: int(status.Code), Msg: status.Msg}
	}
	return nil
}

// TransferGroupOwner 把群主转让给指定群成员（仅群主可用）。转让成功后原群主
// 变成普通成员，操作不可撤销。
//
// 该接口未收录在机器人群 API 文档中，但官方 Web 客户端使用
// POST /v1/group/transfer-group（JSON {groupId, userId}）调用，实测
// chat-go.jwzhd.com/v1/group/transfer-group 可用。
func (c *Client) TransferGroupOwner(ctx context.Context, token, groupID, userID string) error {
	groupID, err := requireGroupAdminGroupID(groupID)
	if err != nil {
		return err
	}
	userID, err = requireGroupAdminUserID(userID)
	if err != nil {
		return err
	}
	_, err = c.postJSON(ctx, "/v1/group/transfer-group", token, transferGroupOwnerRequest{
		GroupID: groupID,
		UserID:  userID,
	})
	return err
}

// transferGroupOwnerRequest 是 POST /v1/group/transfer-group 的请求体。
type transferGroupOwnerRequest struct {
	GroupID string `json:"groupId"`
	UserID  string `json:"userId"`
}

// GroupBots 获取群内的机器人列表（按服务端返回顺序）。
//
// Endpoint: POST /v1/group/bot-list
// (protobuf BotListRequest{group_id=2} / BotListResponse{status=1, bot=2})。
// 响应中的指令（instruction=3）与快捷菜单（menu=4）本包不使用，解码时按未知
// 字段跳过。status.Code != 1 时返回 *APIError。
func (c *Client) GroupBots(ctx context.Context, token, groupID string) ([]GroupBot, error) {
	groupID, err := requireGroupAdminGroupID(groupID)
	if err != nil {
		return nil, err
	}
	raw, err := c.postProto(ctx, "/v1/group/bot-list", token, encodeBotListRequest(groupID))
	if err != nil {
		return nil, err
	}
	status, bots, err := decodeBotListResponse(raw)
	if err != nil {
		return nil, fmt.Errorf("解析群机器人列表失败: %w", err)
	}
	if status.Code != 1 {
		return nil, &APIError{Code: int(status.Code), Msg: status.Msg}
	}
	return bots, nil
}

// GroupInstructions 获取群内的指令列表（按服务端返回顺序）。
//
// auth 是每条指令的可用状态（0 所有人可用、1 所有人禁用、2 群主可用、
// 3 群主管理员可用）；服务端未返回 auth 时按 0 处理。sort 文档未说明含义，
// 原样返回。
//
// Endpoint: POST /v1/group/instruction-list (JSON {groupId},
// 响应 data.instructions)。
func (c *Client) GroupInstructions(ctx context.Context, token, groupID string) ([]GroupInstruction, error) {
	groupID, err := requireGroupAdminGroupID(groupID)
	if err != nil {
		return nil, err
	}
	env, err := c.postJSON(ctx, "/v1/group/instruction-list", token, groupIDRequest{GroupID: groupID})
	if err != nil {
		return nil, err
	}
	if len(env.Data) == 0 {
		return nil, nil
	}
	var data struct {
		Instructions []struct {
			BotID   string `json:"botId"`
			BotName string `json:"botName"`
			Name    string `json:"name"`
			Desc    string `json:"desc"`
			ID      int64  `json:"id"`
			Sort    int64  `json:"sort"`
			Auth    int32  `json:"auth"`
		} `json:"instructions"`
	}
	if err := json.Unmarshal(env.Data, &data); err != nil {
		return nil, fmt.Errorf("解析群指令列表失败: %w", err)
	}
	instructions := make([]GroupInstruction, 0, len(data.Instructions))
	for _, item := range data.Instructions {
		instructions = append(instructions, GroupInstruction{
			ID:      item.ID,
			BotID:   item.BotID,
			BotName: item.BotName,
			Name:    item.Name,
			Desc:    item.Desc,
			Sort:    item.Sort,
			Auth:    item.Auth,
		})
	}
	return instructions, nil
}

// groupIDRequest 是只带群聊 ID 的 JSON 请求体。
type groupIDRequest struct {
	GroupID string `json:"groupId"`
}

// GroupBotPermissions 获取指定机器人在该群内的权限开关。
//
// 文档没有给出该接口的请求体示例，这里按机器人定位字段发送
// {"groupId":"...","botId":"..."}（与 group-permission-edit 的定位字段一致；
// 官方客户端也按这两个字段查询）。响应缺少 data 时返回全 false 的零值，与
// 服务端“默认全部不允许”的语义一致。
//
// Endpoint: POST /v1/bot/group-permission-get (JSON)。
func (c *Client) GroupBotPermissions(ctx context.Context, token, groupID, botID string) (GroupBotPermissions, error) {
	groupID, err := requireGroupAdminGroupID(groupID)
	if err != nil {
		return GroupBotPermissions{}, err
	}
	botID, err = requireGroupAdminBotID(botID)
	if err != nil {
		return GroupBotPermissions{}, err
	}
	env, err := c.postJSON(ctx, "/v1/bot/group-permission-get", token, groupBotPermissionRequest{
		GroupID: groupID,
		BotID:   botID,
	})
	if err != nil {
		return GroupBotPermissions{}, err
	}
	var perms GroupBotPermissions
	if len(env.Data) == 0 {
		return perms, nil
	}
	var data struct {
		AllowEditGroupInfo  int32 `json:"allowEditGroupInfo"`
		AllowGagMember      int32 `json:"allowGagMember"`
		AllowRemoveMember   int32 `json:"allowRemoveMember"`
		AllowGroupTagManage int32 `json:"allowGroupTagManage"`
	}
	if err := json.Unmarshal(env.Data, &data); err != nil {
		return GroupBotPermissions{}, fmt.Errorf("解析群机器人权限失败: %w", err)
	}
	perms.AllowEditGroupInfo = data.AllowEditGroupInfo != 0
	perms.AllowGagMember = data.AllowGagMember != 0
	perms.AllowRemoveMember = data.AllowRemoveMember != 0
	perms.AllowGroupTagManage = data.AllowGroupTagManage != 0
	return perms, nil
}

// groupBotPermissionRequest 是 POST /v1/bot/group-permission-get 的请求体。
// 文档未给出请求体示例，字段名与 group-permission-edit 保持一致。
type groupBotPermissionRequest struct {
	GroupID string `json:"groupId"`
	BotID   string `json:"botId"`
}

// EditGroupBotPermissions 修改指定机器人在该群内的权限开关（仅群主可用）。
// bool 按接口要求编码为 0/1。
//
// Endpoint: POST /v1/bot/group-permission-edit
// (JSON {botId, groupId, allowEditGroupInfo, allowGagMember,
// allowRemoveMember, allowGroupTagManage})。
func (c *Client) EditGroupBotPermissions(ctx context.Context, token, groupID, botID string, perms GroupBotPermissions) error {
	groupID, err := requireGroupAdminGroupID(groupID)
	if err != nil {
		return err
	}
	botID, err = requireGroupAdminBotID(botID)
	if err != nil {
		return err
	}
	_, err = c.postJSON(ctx, "/v1/bot/group-permission-edit", token, groupBotPermissionEditRequest{
		BotID:               botID,
		GroupID:             groupID,
		AllowEditGroupInfo:  boolToInt32(perms.AllowEditGroupInfo),
		AllowGagMember:      boolToInt32(perms.AllowGagMember),
		AllowRemoveMember:   boolToInt32(perms.AllowRemoveMember),
		AllowGroupTagManage: boolToInt32(perms.AllowGroupTagManage),
	})
	return err
}

// groupBotPermissionEditRequest 是 POST /v1/bot/group-permission-edit 的请求体，
// 字段顺序与文档一致。
type groupBotPermissionEditRequest struct {
	BotID               string `json:"botId"`
	GroupID             string `json:"groupId"`
	AllowEditGroupInfo  int32  `json:"allowEditGroupInfo"`
	AllowGagMember      int32  `json:"allowGagMember"`
	AllowRemoveMember   int32  `json:"allowRemoveMember"`
	AllowGroupTagManage int32  `json:"allowGroupTagManage"`
}

// RemoveGroupBot 把指定机器人移出群聊。
//
// Endpoint: POST /v1/group/remove-bot (JSON {groupId, botId})。
func (c *Client) RemoveGroupBot(ctx context.Context, token, groupID, botID string) error {
	groupID, err := requireGroupAdminGroupID(groupID)
	if err != nil {
		return err
	}
	botID, err = requireGroupAdminBotID(botID)
	if err != nil {
		return err
	}
	_, err = c.postJSON(ctx, "/v1/group/remove-bot", token, removeGroupBotRequest{
		GroupID: groupID,
		BotID:   botID,
	})
	return err
}

// removeGroupBotRequest 是 POST /v1/group/remove-bot 的请求体。
type removeGroupBotRequest struct {
	GroupID string `json:"groupId"`
	BotID   string `json:"botId"`
}

// ---------------------------------------------------------------------------
// argument validation

// requireGroupAdminGroupID 校验群聊 ID 并去掉首尾空白。
func requireGroupAdminGroupID(groupID string) (string, error) {
	groupID = strings.TrimSpace(groupID)
	if groupID == "" {
		return "", fmt.Errorf("群聊 ID 不能为空")
	}
	return groupID, nil
}

// requireGroupAdminBotID 校验机器人 ID 并去掉首尾空白。
func requireGroupAdminBotID(botID string) (string, error) {
	botID = strings.TrimSpace(botID)
	if botID == "" {
		return "", fmt.Errorf("机器人 ID 不能为空")
	}
	return botID, nil
}

// requireGroupAdminUserID 校验用户 ID 并去掉首尾空白。
func requireGroupAdminUserID(userID string) (string, error) {
	userID = strings.TrimSpace(userID)
	if userID == "" {
		return "", fmt.Errorf("用户 ID 不能为空")
	}
	return userID, nil
}

// boolToInt32 把权限开关编码为接口要求的 0（关闭）/ 1（开启）。
func boolToInt32(v bool) int32 {
	if v {
		return 1
	}
	return 0
}
