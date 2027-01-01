package api

// Role says who may call an RPC method once several people share one server
// (public-access plan, phase 3: members chat, admins change the server).
// Today every device and session is the owner's, so nothing is refused yet.
// The lists exist so that every method gets a role when it is added:
// TestRoles_EveryMethodHasOne fails for a method in neither list.
type Role string

const (
	RoleMember Role = "member" // anyone who can chat
	RoleAdmin  Role = "admin"  // changes agents, tools, keys, tasks, backups or the server
)

// MemberMethods can be called by anyone who can chat: messages, files,
// search, saved and pinned, reminders, their own About me, push and account.
// Who may see which channel is decided inside them (phase 4).
var MemberMethods = map[string]bool{
	"AboutMe": true, "ActiveRuns": true, "AnswerNotMember": true, "Cancel": true,
	"CancelTimer": true, "CatchUp": true, "ChangePassword": true, "ChannelMembers": true,
	"ConfirmIdentity": true, "ConfirmTwoFactor": true, "DefaultModel": true,
	"DeleteMessage": true, "Devices": true, "DismissAsk": true, "EditMessage": true,
	"ExportChannel": true, "GetFile": true, "Goal": true, "History": true, "ListFiles": true,
	"MarkRead": true, "Me": true, "Models": true, "NeedsYou": true, "NewBackupCodes": true,
	"NewPairCode": true, "Pin": true, "Pinned": true, "PushStatus": true,
	"PushSubscribe": true, "PushTest": true, "PushUnsubscribe": true, "QuickPrompts": true,
	"React": true, "Reactions": true, "RemindMe": true, "RemoveDevice": true,
	"Research": true, "ResolveApproval": true, "Retry": true, "Save": true, "Saved": true,
	"Search": true, "Send": true, "SendFiles": true, "SendLater": true, "SetAboutMe": true,
	"SetQuickPrompts": true, "SetViewing": true, "SkillMarkdown": true, "Skills": true,
	"SpeakMessage": true, "StartTwoFactor": true, "Status": true, "Task": true,
	"Thread": true, "Timers": true, "Transcribe": true, "TranslateMessage": true,
	"TurnOffTwoFactor": true, "UnreadCounts": true, "UpdateInfo": true, "UploadFile": true,
	"Usage": true,
}

// AdminMethods change or show how the server and its agents are set up:
// agents, skills, tools and MCP servers, models and keys, scheduled tasks and
// watchers, projects and coding tasks, Telegram, backups, limits, sign-in.
var AdminMethods = map[string]bool{
	"Activity": true, "AddCatalogApp": true, "AddChannelMember": true, "AddDocument": true,
	"AddNote": true, "AddProvider": true, "ArchiveChannel": true, "BackupNow": true,
	"CheckWatch": true, "ClaudeCode": true, "ClaudeStatus": true, "CloseTask": true,
	"CodingAgents": true, "CreateChannel": true, "CreateChannelWith": true,
	"DeleteAgent": true, "DeleteChannel": true, "DeleteDocument": true,
	"DeleteMCPServer": true, "DeleteNote": true, "DeleteProject": true, "DeleteRoutine": true,
	"DeleteSkill": true, "Documents": true, "ExportAgents": true, "ExportTeam": true,
	"GetAgentFile": true, "HasWatchMailPassword": true, "Health": true, "ImportAgents": true,
	"ImportTeam": true, "KeepTask": true, "Keys": true, "LinkTelegramGroup": true,
	"ListAgentFiles": true, "ListBackups": true, "LocalModels": true, "MCPCatalog": true,
	"MCPServers": true, "MergeTask": true, "NewRoutineLink": true, "NoteHistory": true,
	"Notes": true, "OpenRouterUsage": true, "PDFReader": true, "ParseSkill": true,
	"PictureModels": true, "Pictures": true, "Projects": true, "ProviderCatalog": true,
	"ProviderUsage": true, "Providers": true, "PushTask": true, "ReadBackup": true,
	"RemoveChannelMember": true, "RemoveProvider": true, "RemoveRoutineLink": true,
	"RemoveTelegramBot": true, "RenameProvider": true, "RestartMCPServer": true,
	"ReviewNow": true, "Routines": true, "RunRoutine": true, "SaveAgent": true,
	"SaveAnthropicKey": true, "SaveLocalModelsURL": true, "SaveMCPServer": true,
	"SaveOpenRouterKey": true, "SaveProject": true, "SaveRoutine": true, "SaveSkill": true,
	"SaveTavilyKey": true, "SetChannelProject": true, "SetClaudeCode": true,
	"SetCodingAgent": true, "SetLocalModels": true, "SetLocalServers": true,
	"SetPDFReader": true, "SetPictures": true, "SetProviderKey": true,
	"SetProviderLimit": true, "SetSpeech": true, "SetTeamLimits": true,
	"SetTelegramBot": true, "SetVoice": true, "SetWatchMailPassword": true,
	"SetWebReadModel": true, "SetWeeklyReview": true, "SetupCheck": true, "SetupSignIn": true,
	"SignOutMCP": true, "Speech": true, "SpeechModels": true, "StartMCPSignIn": true,
	"TeamLimits": true, "TeamTemplates": true, "TelegramGroup": true, "TelegramStatus": true,
	"TestWebSearch": true, "UnarchiveChannel": true, "UndoNoteChange": true, "UndoTask": true,
	"UnlinkTelegram": true, "UnlinkTelegramGroup": true, "Voice": true, "VoiceModels": true,
	"WebStatus": true, "WeeklyReview": true,
}

// MethodRole is the role an RPC method needs; ok is false for a name in
// neither list.
func MethodRole(name string) (r Role, ok bool) {
	switch {
	case MemberMethods[name]:
		return RoleMember, true
	case AdminMethods[name]:
		return RoleAdmin, true
	}
	return "", false
}
