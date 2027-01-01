// Calls to Go and the server, their events, and the app state that all files share.

import {Call, Events} from "gotong-runtime";

// Bound Go methods (see chatservice.go). Calling by name avoids depending
// on the generated bindings folder.
export const local = (method, ...args) => Call.ByName(`main.ChatService.${method}`, ...args);

// The calls go to gotong-server through Go (ChatService.RemoteCall), and
// Go relays the server's live events as the same window events. These
// calls always stay on this device:
const LOCAL_ONLY = new Set(["Connection", "SetConnection", "TestConnection", "RemoteCall", "RemoteState",
    "Pair", "Disconnect", "SaveStart", "SaveWrite", "SaveEnd", "SaveCancel"]);
// The desktop app is a client of a gotong-server: mode "remote" (set up) or
// "setup" (no server yet: show the connect screen). The web app is "web".
export let conn = {mode: "setup"}; // from Connection()
export function setConn(c) {
    conn = c;
}

const rawCall = (method, ...args) =>
    conn.mode === "remote" && !LOCAL_ONLY.has(method) ? local("RemoteCall", method, args) : local(method, ...args);

// Once sign-in is on, risky calls (keys, tools, pairing) answer
// "confirm_needed" until the person enters their password again
// (account.js sets the hook that asks); then the call is tried once more.
let confirmHook = null;
export function setConfirmHook(fn) {
    confirmHook = fn;
}

export const call = async (method, ...args) => {
    try {
        return await rawCall(method, ...args);
    } catch (err) {
        const text = String(err?.message ?? err);
        if (!confirmHook || method === "ConfirmIdentity" || !text.includes("confirm_needed")) throw err;
        if (!await confirmHook()) throw new Error(text.replace(/^.*?confirm_needed:\s*/, ""));
        return rawCall(method, ...args);
    }
};

export const on = (name, fn) => Events.On(name, fn);

export const go = {
    status: () => call("Status"),
    setViewing: (viewer, channelId, threadRootId) => call("SetViewing", viewer, channelId, threadRootId),
    createChannel: (name, agent) => call("CreateChannel", name, agent),
    createChannelWith: (name, agent, members) => call("CreateChannelWith", name, agent, members),
    channelMembers: (id) => call("ChannelMembers", id),
    addChannelMember: (id, handle) => call("AddChannelMember", id, handle),
    removeChannelMember: (id, handle) => call("RemoveChannelMember", id, handle),
    answerNotMember: (id, add) => call("AnswerNotMember", id, add),
    archiveChannel: (id) => call("ArchiveChannel", id),
    unarchiveChannel: (id) => call("UnarchiveChannel", id),
    deleteChannel: (id) => call("DeleteChannel", id),
    telegramStatus: (h) => call("TelegramStatus", h),
    setTelegramBot: (h, token) => call("SetTelegramBot", h, token),
    removeTelegramBot: (h) => call("RemoveTelegramBot", h),
    unlinkTelegram: (h) => call("UnlinkTelegram", h),
    telegramGroup: (ch) => call("TelegramGroup", ch),
    linkTelegramGroup: (ch, h) => call("LinkTelegramGroup", ch, h),
    unlinkTelegramGroup: (ch) => call("UnlinkTelegramGroup", ch),
    listFiles: (name, channelId, before) => call("ListFiles", name, channelId, before),
    listAgentFiles: (name) => call("ListAgentFiles", name),
    getAgentFile: (folder, path) => call("GetAgentFile", folder, path),
    markRead: (id) => call("MarkRead", id),
    unreadCounts: () => call("UnreadCounts"),
    catchUp: () => call("CatchUp"),
    save: (id, save) => call("Save", id, save),
    saved: () => call("Saved"),
    remindMe: (id, at) => call("RemindMe", id, at),
    research: (channelId, threadRootId, text) => call("Research", channelId, threadRootId, text),
    goal: (channelId, threadRootId, text, rounds, budgetUsd) => call("Goal", channelId, threadRootId, text, rounds, budgetUsd),
    sendLater: (channelId, threadRootId, text, at) => call("SendLater", channelId, threadRootId, text, at),
    timers: () => call("Timers"),
    cancelTimer: (id) => call("CancelTimer", id),
    quickPrompts: () => call("QuickPrompts"),
    translateMessage: (id, lang) => call("TranslateMessage", id, lang),
    setQuickPrompts: (list) => call("SetQuickPrompts", list),
    backupNow: () => call("BackupNow"),
    listBackups: () => call("ListBackups"),
    readBackup: (name, offset) => call("ReadBackup", name, offset),
    history: (channelId) => call("History", channelId),
    exportChannel: (channelId) => call("ExportChannel", channelId),
    needsYou: () => call("NeedsYou"),
    dismissAsk: (id) => call("DismissAsk", id),
    thread: (rootId) => call("Thread", rootId),
    send: (channelId, threadRootId, text) => call("Send", channelId, threadRootId, text),
    sendFiles: (channelId, threadRootId, text, fileIds) => call("SendFiles", channelId, threadRootId, text, fileIds),
    uploadFile: (name, dataBase64) => call("UploadFile", name, dataBase64),
    getFile: (id) => call("GetFile", id),
    retry: (messageId, model) => call("Retry", messageId, model),
    voice: () => call("Voice"),
    setVoice: (model, language) => call("SetVoice", model, language),
    voiceModels: () => call("VoiceModels"),
    weeklyReview: () => call("WeeklyReview"),
    setWeeklyReview: (on) => call("SetWeeklyReview", on),
    reviewNow: () => call("ReviewNow"),
    pictures: () => call("Pictures"),
    setPictures: (model) => call("SetPictures", model),
    pictureModels: () => call("PictureModels"),
    transcribe: (data, format) => call("Transcribe", data, format),
    editMessage: (id, text) => call("EditMessage", id, text),
    updateInfo: () => call("UpdateInfo"),
    deleteMessage: (id) => call("DeleteMessage", id),
    react: (id, emoji) => call("React", id, emoji),
    pin: (id, pin) => call("Pin", id, pin),
    pinned: (channelId) => call("Pinned", channelId),
    cancel: (runId) => call("Cancel", runId),
    activeRuns: (channelId) => call("ActiveRuns", channelId),
    saveAgent: (agent, isNew) => call("SaveAgent", agent, isNew),
    deleteAgent: (handle) => call("DeleteAgent", handle),
    health: () => call("Health"),
    setupCheck: () => call("SetupCheck"),
    checkWatch: (w, id) => call("CheckWatch", w, id || ""),
    speech: () => call("Speech"),
    setSpeech: (model, voice, telegram) => call("SetSpeech", model, voice, telegram),
    speechModels: () => call("SpeechModels"),
    speakMessage: (id) => call("SpeakMessage", id),
    setWatchMailPassword: (host, user, pw) => call("SetWatchMailPassword", host, user, pw),
    hasWatchMailPassword: (host, user) => call("HasWatchMailPassword", host, user),
    resolveApproval: (id, allow, always) => call("ResolveApproval", id, allow, always),
    models: () => call("Models"),
    defaultModel: () => call("DefaultModel"),
    usage: () => call("Usage"),
    activity: (handle) => call("Activity", handle),
    search: (q) => call("Search", q),
    notes: (handle) => call("Notes", handle),
    noteHistory: (handle) => call("NoteHistory", handle),
    undoNoteChange: (handle, id) => call("UndoNoteChange", handle, id),
    addNote: (handle, text) => call("AddNote", handle, text),
    deleteNote: (handle, id) => call("DeleteNote", handle, id),
    exportTeam: (name) => call("ExportTeam", name),
    importTeam: (md, apply) => call("ImportTeam", md, apply),
    teamTemplates: () => call("TeamTemplates"),
    routines: () => call("Routines"),
    saveRoutine: (r) => call("SaveRoutine", r),
    deleteRoutine: (id) => call("DeleteRoutine", id),
    runRoutine: (id) => call("RunRoutine", id),
    newRoutineLink: (id) => call("NewRoutineLink", id),
    removeRoutineLink: (id) => call("RemoveRoutineLink", id),
    localModels: () => call("LocalModels"),
    setLocalModels: (url) => call("SetLocalModels", url),
    setLocalServers: (servers) => call("SetLocalServers", servers),
    documents: (handle) => call("Documents", handle),
    addDocument: (handle, name, text) => call("AddDocument", handle, name, text),
    deleteDocument: (id) => call("DeleteDocument", id),
    mcpServers: () => call("MCPServers"),
    saveMCPServer: (name, cfg, isNew) => call("SaveMCPServer", name, cfg, isNew),
    restartMCPServer: (name) => call("RestartMCPServer", name),
    deleteMCPServer: (name) => call("DeleteMCPServer", name),
    mcpCatalog: () => call("MCPCatalog"),
    addCatalogApp: (id) => call("AddCatalogApp", id),
    startMCPSignIn: (name, base) => call("StartMCPSignIn", name, base),
    signOutMCP: (name) => call("SignOutMCP", name),
    skills: () => call("Skills"),
    saveSkill: (sk, isNew, agents) => call("SaveSkill", sk, isNew, agents),
    deleteSkill: (id) => call("DeleteSkill", id),
    parseSkill: (md) => call("ParseSkill", md),
    skillMarkdown: (sk) => call("SkillMarkdown", sk),
    connection: () => call("Connection"),
    devices: () => call("Devices"),
    me: () => call("Me"),
    setupSignIn: (username, password) => call("SetupSignIn", username, password),
    changePassword: (current, next) => call("ChangePassword", current, next),
    startTwoFactor: (password) => call("StartTwoFactor", password),
    confirmTwoFactor: (code) => call("ConfirmTwoFactor", code),
    turnOffTwoFactor: () => call("TurnOffTwoFactor"),
    newBackupCodes: () => call("NewBackupCodes"),
    confirmIdentity: (password, code) => call("ConfirmIdentity", password, code),
    newPairCode: (name) => call("NewPairCode", name),
    removeDevice: (name) => call("RemoveDevice", name),
    setConnection: (url, token) => call("SetConnection", url, token),
    testConnection: (url, token) => call("TestConnection", url, token),
    webStatus: () => call("WebStatus"),
    keys: () => call("Keys"),
    saveOpenRouterKey: (key) => call("SaveOpenRouterKey", key),
    saveTavilyKey: (key) => call("SaveTavilyKey", key),
    claudeStatus: () => call("ClaudeStatus"),
    saveAnthropicKey: (key) => call("SaveAnthropicKey", key),
    providerCatalog: () => call("ProviderCatalog"),
    providers: () => call("Providers"),
    addProvider: (provider, name, key, url) => call("AddProvider", provider, name, key, url || ""),
    renameProvider: (id, name) => call("RenameProvider", id, name),
    setProviderKey: (id, key) => call("SetProviderKey", id, key),
    removeProvider: (id) => call("RemoveProvider", id),
    providerUsage: (id) => call("ProviderUsage", id),
    setProviderLimit: (id, usd) => call("SetProviderLimit", id, usd),
    saveLocalModelsURL: (url) => call("SaveLocalModelsURL", url),
    aboutMe: () => call("AboutMe"),
    setAboutMe: (text) => call("SetAboutMe", text),
    testWebSearch: () => call("TestWebSearch"),
    setWebReadModel: (model) => call("SetWebReadModel", model),
    pdfReader: () => call("PDFReader"),
    setPDFReader: (mode, model) => call("SetPDFReader", mode, model),
    teamLimits: () => call("TeamLimits"),
    openRouterUsage: () => call("OpenRouterUsage"),
    setTeamLimits: (l) => call("SetTeamLimits", l),
    projects: () => call("Projects"),
    saveProject: (p, oldName) => call("SaveProject", p, oldName),
    deleteProject: (name) => call("DeleteProject", name),
    claudeCode: () => call("ClaudeCode"),
    setClaudeCode: (s) => call("SetClaudeCode", s),
    codingAgents: () => call("CodingAgents"),
    setCodingAgent: (id, s) => call("SetCodingAgent", id, s),
    setChannelProject: (id, name) => call("SetChannelProject", id, name),
    task: (rootId) => call("Task", rootId),
    keepTask: (rootId) => call("KeepTask", rootId),
    undoTask: (rootId) => call("UndoTask", rootId),
    mergeTask: (rootId) => call("MergeTask", rootId),
    pushTask: (rootId) => call("PushTask", rootId),
    closeTask: (rootId) => call("CloseTask", rootId),
};

export const $ = (id) => document.getElementById(id);

export const state = {
    agents: [],
    tools: [],         // tool names, for per-tool policies
    channels: [],      // [{id, kind, name, dmAgent, defaultAgent}]
    current: null,     // channel id shown in the middle
    thread: null,      // root message id shown in the thread panel
    unread: new Map(), // channel id → new agent messages since you read it (kept on the server)
    asks: [], // agent replies that wait for you (@you)
    runs: new Map(),   // runId -> {channelId, threadRootId, el, body, text, tools}
    cost: 0,
};
