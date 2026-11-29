package api

// 群管理接口的手写 protobuf 编解码。
//
// 覆盖 ../yhchatAPI/src/full.proto 中的群管理消息：
//
//	message EditGroupRequest {
//	  string group_id = 2;
//	  string name = 3;
//	  string introduction = 4;
//	  string avatar_url = 5;
//	  bool direct_join = 6;
//	  bool history_msg = 7;
//	  string category_name = 8;
//	  uint64 category_id = 9;
//	  bool private = 10;
//	  bool hide_group_members = 11;
//	}
//	message DismissGroupRequest {
//	  string group_id = 2;
//	}
//	message BotListRequest {
//	  string group_id = 2;
//	}
//	message BotListResponse {
//	  Status status = 1;
//	  repeated BotData bot = 2;
//	  repeated InstructionData instruction = 3; // 本包不使用，跳过
//	  repeated MenuData menu = 4;               // 本包不使用，跳过
//	}
//	message BotData {
//	  string bot_id = 1;
//	  string name = 2;
//	  int64 name_id = 3;        // 跳过
//	  string avatar_url = 4;
//	  int64 avatar_id = 5;      // 跳过
//	  string introduction = 6;
//	  ...                        // 其余字段跳过
//	}
//
// StatusResponse{status=1} 复用 chat_proto.go 的 decodeStatusResponse。解码行为
// 与 proto.Unmarshal 一致：未知字段（包括已知字段号但 wire type 不符）被跳过，
// 截断或非法的输入返回错误且不会 panic。空的 HTTP 200 响应体从来不是这些接口
// 的可用响应，因此直接报错。

import (
	"errors"
	"fmt"
)

// errDecodeGroupAdmin 由群管理 protobuf 解析失败包裹，便于调用方用 errors.Is
// 判断响应体格式错误。
var errDecodeGroupAdmin = errors.New("api: invalid group admin protobuf")

// EditGroupRequest 字段号。
const (
	editGroupRequestGroupIDField          = 2
	editGroupRequestNameField             = 3
	editGroupRequestIntroductionField     = 4
	editGroupRequestAvatarURLField        = 5
	editGroupRequestDirectJoinField       = 6
	editGroupRequestHistoryMsgField       = 7
	editGroupRequestCategoryNameField     = 8
	editGroupRequestCategoryIDField       = 9
	editGroupRequestPrivateField          = 10
	editGroupRequestHideGroupMembersField = 11
)

// DismissGroupRequest / BotListRequest 字段号。
const (
	dismissGroupRequestGroupIDField = 2
	botListRequestGroupIDField      = 2
)

// BotListResponse 字段号。instruction=3 与 menu=4 本包不使用，按未知字段跳过。
const (
	botListResponseStatusField = 1
	botListResponseBotField    = 2
)

// BotData 字段号（只保留 TUI 需要的 4 个字段）。
const (
	botDataBotIDField        = 1
	botDataNameField         = 2
	botDataAvatarURLField    = 4
	botDataIntroductionField = 6
)

// ---------------------------------------------------------------------------
// request encoders

// encodeEditGroupRequest 编码 EditGroupRequest。
//
// 该接口是覆盖式编辑，proto3 的零值（空字符串 / false / 0）与不发送解析结果
// 相同，因此只编码非零字段，与 proto3 生成的编码器行为一致。
func encodeEditGroupRequest(edit GroupEdit) []byte {
	var b []byte
	if edit.GroupID != "" {
		b = pbAppendString(b, editGroupRequestGroupIDField, edit.GroupID)
	}
	if edit.Name != "" {
		b = pbAppendString(b, editGroupRequestNameField, edit.Name)
	}
	if edit.Introduction != "" {
		b = pbAppendString(b, editGroupRequestIntroductionField, edit.Introduction)
	}
	if edit.AvatarURL != "" {
		b = pbAppendString(b, editGroupRequestAvatarURLField, edit.AvatarURL)
	}
	if edit.DirectJoin {
		b = pbAppendVarint(b, editGroupRequestDirectJoinField, 1)
	}
	if edit.HistoryMsg {
		b = pbAppendVarint(b, editGroupRequestHistoryMsgField, 1)
	}
	if edit.CategoryName != "" {
		b = pbAppendString(b, editGroupRequestCategoryNameField, edit.CategoryName)
	}
	if edit.CategoryID != 0 {
		b = pbAppendVarint(b, editGroupRequestCategoryIDField, edit.CategoryID)
	}
	if edit.Private {
		b = pbAppendVarint(b, editGroupRequestPrivateField, 1)
	}
	if edit.HideGroupMembers {
		b = pbAppendVarint(b, editGroupRequestHideGroupMembersField, 1)
	}
	return b
}

// encodeDismissGroupRequest 编码 DismissGroupRequest{group_id=2}。
func encodeDismissGroupRequest(groupID string) []byte {
	return pbAppendString(nil, dismissGroupRequestGroupIDField, groupID)
}

// encodeBotListRequest 编码 BotListRequest{group_id=2}。
func encodeBotListRequest(groupID string) []byte {
	return pbAppendString(nil, botListRequestGroupIDField, groupID)
}

// ---------------------------------------------------------------------------
// response decoders

// decodeGroupAdminStatusResponse 解码群管理接口的 StatusResponse{status=1}，
// 并把空响应体和解码错误统一包裹到 errDecodeGroupAdmin 下。
func decodeGroupAdminStatusResponse(b []byte) (Status, error) {
	if len(b) == 0 {
		return Status{}, fmt.Errorf("%w: empty body", errDecodeGroupAdmin)
	}
	status, err := decodeStatusResponse(b)
	if err != nil {
		return status, fmt.Errorf("%w: %w", errDecodeGroupAdmin, err)
	}
	return status, nil
}

// decodeBotListResponse 解码 BotListResponse，返回状态与按服务端顺序排列的
// 机器人列表。instruction 与 menu 字段由 default 分支按未知字段跳过。
func decodeBotListResponse(b []byte) (Status, []GroupBot, error) {
	var (
		status Status
		bots   []GroupBot
	)
	if len(b) == 0 {
		return status, nil, fmt.Errorf("%w: empty body", errDecodeGroupAdmin)
	}
	for len(b) > 0 {
		num, typ, next, err := consumeTag(b)
		if err != nil {
			return status, nil, fmt.Errorf("%w: %w", errDecodeGroupAdmin, err)
		}
		b = next
		switch num {
		case botListResponseStatusField:
			value, rest, ok, err := consumeBytesField(num, typ, b)
			if err != nil {
				return status, nil, fmt.Errorf("%w: status: %w", errDecodeGroupAdmin, err)
			}
			b = rest
			if !ok {
				continue
			}
			decoded, decodeErr := decodeStatus(value)
			if decodeErr != nil {
				return status, nil, fmt.Errorf("%w: status: %w", errDecodeGroupAdmin, decodeErr)
			}
			status = decoded
		case botListResponseBotField:
			value, rest, ok, err := consumeBytesField(num, typ, b)
			if err != nil {
				return status, nil, fmt.Errorf("%w: bot: %w", errDecodeGroupAdmin, err)
			}
			b = rest
			if !ok {
				continue
			}
			bot, decodeErr := decodeBotData(value)
			if decodeErr != nil {
				return status, nil, fmt.Errorf("%w: bot: %w", errDecodeGroupAdmin, decodeErr)
			}
			bots = append(bots, bot)
		default:
			b, err = skipField(num, typ, b)
			if err != nil {
				return status, nil, fmt.Errorf("%w: %w", errDecodeGroupAdmin, err)
			}
		}
	}
	return status, bots, nil
}

// decodeBotData 解码 BotListResponse.bot（BotData），只保留机器人 ID、名称、
// 头像 URL 与简介，其余字段按未知字段跳过。
func decodeBotData(b []byte) (GroupBot, error) {
	var bot GroupBot
	for len(b) > 0 {
		num, typ, next, err := consumeTag(b)
		if err != nil {
			return bot, err
		}
		b = next
		switch num {
		case botDataBotIDField:
			if err := decodeStringField(num, typ, &b, &bot.BotID); err != nil {
				return bot, fmt.Errorf("bot_id: %w", err)
			}
		case botDataNameField:
			if err := decodeStringField(num, typ, &b, &bot.Name); err != nil {
				return bot, fmt.Errorf("name: %w", err)
			}
		case botDataAvatarURLField:
			if err := decodeStringField(num, typ, &b, &bot.AvatarURL); err != nil {
				return bot, fmt.Errorf("avatar_url: %w", err)
			}
		case botDataIntroductionField:
			if err := decodeStringField(num, typ, &b, &bot.Introduction); err != nil {
				return bot, fmt.Errorf("introduction: %w", err)
			}
		default:
			b, err = skipField(num, typ, b)
			if err != nil {
				return bot, err
			}
		}
	}
	return bot, nil
}
