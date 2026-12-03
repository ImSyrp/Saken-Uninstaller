//go:build windows

package system

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	hunterReticleSize    = 56
	hunterTooltipW       = 368
	hunterTooltipH       = 74
	hunterIconMargin     = 90
	hunterIdleY          = 48
	hunterClassReticle   = "SakenHunterReticleClass"
	hunterClassTooltip   = "SakenHunterTooltipClass"
	hunterClassHighlight = "SakenHunterHighlightClass"

	wsPopup         uintptr = 0x80000000
	wsVisible       uintptr = 0x10000000
	wsExTopMost     uintptr = 0x00000008
	wsExToolWindow  uintptr = 0x00000080
	wsExLayered     uintptr = 0x00080000
	wsExTransparent uintptr = 0x00000020
	wsExNoActivate  uintptr = 0x08000000

	gwlExStyle = ^uintptr(19) // -20 in uintptr two's complement

	wmNull           uint32 = 0x0000
	wmDestroy        uint32 = 0x0002
	wmPaint          uint32 = 0x000F
	wmClose          uint32 = 0x0010
	wmEraseBkgnd     uint32 = 0x0014
	wmSetCursor      uint32 = 0x0020
	wmKeyDown        uint32 = 0x0100
	wmMouseMove      uint32 = 0x0200
	wmLButtonDown    uint32 = 0x0201
	wmLButtonUp      uint32 = 0x0202
	wmLButtonDblClk  uint32 = 0x0203
	wmRButtonUp      uint32 = 0x0205
	wmCaptureChanged uint32 = 0x0215

	swHide         uintptr = 0
	swShow         uintptr = 5
	swShowNA       uintptr = 8
	hwndTopMost    uintptr = ^uintptr(0) // HWND(-1)
	hwndNoTopMost  uintptr = ^uintptr(1) // HWND(-2)
	swpNoSize      uintptr = 0x0001
	swpNoMove      uintptr = 0x0002
	swpNoZOrder    uintptr = 0x0004
	swpNoActivate  uintptr = 0x0010
	swpShowWindow  uintptr = 0x0040
	swpHideWindow  uintptr = 0x0080
	ulwAlpha       uintptr = 0x00000002
	lwaColorKey    uintptr = 0x00000001
	lwaAlpha       uintptr = 0x00000002
	acSrcOver      byte    = 0x00
	acSrcAlpha     byte    = 0x01
	smCxScreen     uintptr = 0
	smCyScreen     uintptr = 1
	smXVirtual     uintptr = 76
	smYVirtual     uintptr = 77
	smCxVirtual    uintptr = 78
	smCyVirtual    uintptr = 79
	gwHwndNext     uintptr = 2
	monitorDefault uintptr = 2 // MONITOR_DEFAULTTONEAREST
	idcCross       uintptr = 32515
	idcHand        uintptr = 32649

	csDblClks       uint32  = 0x0008
	dtLeft          uintptr = 0x00000000
	dtNoPrefix      uintptr = 0x00000800
	dtSingleLine    uintptr = 0x00000020
	dtPathEllipsis  uintptr = 0x00004000
	dtEndEllipsis   uintptr = 0x00008000
	transparentMode uintptr = 1
	fwNormal        uintptr = 400
	fwSemibold      uintptr = 600
	defaultCharset  uintptr = 1
	dibRGBColors    uintptr = 0

	lvmGetItemCount uintptr = 0x1004
	lvmGetItemRect  uintptr = 0x100E
	lvmGetItemTextW uintptr = 0x1073
	lvirBounds      int32   = 0
	csidlDesktopDir uintptr = 0x0010
	csidlCommonDesk uintptr = 0x0019

	mfString    uintptr = 0x00000000
	mfChecked   uintptr = 0x00000008
	mfPopup     uintptr = 0x00000010
	mfSeparator uintptr = 0x00000800
	tpmRightBtn uintptr = 0x0002
	tpmReturn   uintptr = 0x0100
	tpmNoNotify uintptr = 0x0080

	mbOK         uintptr = 0x00000000
	mbYesNo      uintptr = 0x00000004
	mbIconWarn   uintptr = 0x00000030
	mbIconInfo   uintptr = 0x00000040
	mbDefButton2 uintptr = 0x00000100
	mbTopMost    uintptr = 0x00040000
	idYes        uintptr = 6

	seeMaskInvokeIDList     uint32  = 0x0000000C
	coinitApartment         uintptr = 0x2
	dwmwaExtendedFrameBound uintptr = 9
	smtoAbortIfHung         uintptr = 0x0002

	hunterCmdUninstall uintptr = 101
	hunterCmdStartup   uintptr = 102
	hunterCmdKill      uintptr = 103
	hunterCmdDelete    uintptr = 104
	hunterCmdFolder    uintptr = 105
	hunterCmdGoogle    uintptr = 106
	hunterCmdProps     uintptr = 107
	hunterCmdRestore   uintptr = 108

	hunterCmdAlwaysOnTop uintptr = 201
	hunterCmdOpacity100  uintptr = 202
	hunterCmdOpacity75   uintptr = 203
	hunterCmdOpacity50   uintptr = 204
	hunterCmdHelp        uintptr = 205
	hunterCmdExit        uintptr = 206
)

var (
	procRegisterClassExW      = user32DLL.NewProc("RegisterClassExW")
	procCreateWindowExW       = user32DLL.NewProc("CreateWindowExW")
	procDestroyWindow         = user32DLL.NewProc("DestroyWindow")
	procDefWindowProcW        = user32DLL.NewProc("DefWindowProcW")
	procGetMessageW           = user32DLL.NewProc("GetMessageW")
	procTranslateMessage      = user32DLL.NewProc("TranslateMessage")
	procDispatchMessageW      = user32DLL.NewProc("DispatchMessageW")
	procPostQuitMessage       = user32DLL.NewProc("PostQuitMessage")
	procPostMessageW          = user32DLL.NewProc("PostMessageW")
	procSendMessageW          = user32DLL.NewProc("SendMessageW")
	procSendMessageTimeoutW   = user32DLL.NewProc("SendMessageTimeoutW")
	procShowWindow            = user32DLL.NewProc("ShowWindow")
	procSetWindowPos          = user32DLL.NewProc("SetWindowPos")
	procGetWindowLongPtrW     = user32DLL.NewProc("GetWindowLongPtrW")
	procSetWindowLongPtrW     = user32DLL.NewProc("SetWindowLongPtrW")
	procUpdateLayeredWindow   = user32DLL.NewProc("UpdateLayeredWindow")
	procSetLayeredWindowAttrs = user32DLL.NewProc("SetLayeredWindowAttributes")
	procSetCapture            = user32DLL.NewProc("SetCapture")
	procReleaseCapture        = user32DLL.NewProc("ReleaseCapture")
	procSetForegroundWindow   = user32DLL.NewProc("SetForegroundWindow")
	procGetSystemMetrics      = user32DLL.NewProc("GetSystemMetrics")
	procGetClassNameW         = user32DLL.NewProc("GetClassNameW")
	procGetParent             = user32DLL.NewProc("GetParent")
	procFindWindowExW         = user32DLL.NewProc("FindWindowExW")
	procScreenToClient        = user32DLL.NewProc("ScreenToClient")
	procGetWindow             = user32DLL.NewProc("GetWindow")
	procGetWindowRect         = user32DLL.NewProc("GetWindowRect")
	procGetClientRect         = user32DLL.NewProc("GetClientRect")
	procGetDC                 = user32DLL.NewProc("GetDC")
	procReleaseDC             = user32DLL.NewProc("ReleaseDC")
	procEnumChildWindows      = user32DLL.NewProc("EnumChildWindows")
	procMonitorFromPoint      = user32DLL.NewProc("MonitorFromPoint")
	procGetMonitorInfoW       = user32DLL.NewProc("GetMonitorInfoW")
	procLoadCursorW           = user32DLL.NewProc("LoadCursorW")
	procSetCursor             = user32DLL.NewProc("SetCursor")
	procInvalidateRect        = user32DLL.NewProc("InvalidateRect")
	procBeginPaint            = user32DLL.NewProc("BeginPaint")
	procEndPaint              = user32DLL.NewProc("EndPaint")
	procFillRect              = user32DLL.NewProc("FillRect")
	procFrameRect             = user32DLL.NewProc("FrameRect")
	procDrawTextW             = user32DLL.NewProc("DrawTextW")
	procCreatePopupMenu       = user32DLL.NewProc("CreatePopupMenu")
	procAppendMenuW           = user32DLL.NewProc("AppendMenuW")
	procTrackPopupMenu        = user32DLL.NewProc("TrackPopupMenu")
	procDestroyMenu           = user32DLL.NewProc("DestroyMenu")
	procMessageBoxW           = user32DLL.NewProc("MessageBoxW")

	procCreateDIBSection = gdi32DLL.NewProc("CreateDIBSection")
	procSelectObject     = gdi32DLL.NewProc("SelectObject")
	procGdiFlush         = gdi32DLL.NewProc("GdiFlush")
	procCreateSolidBrush = gdi32DLL.NewProc("CreateSolidBrush")
	procCreateFontW      = gdi32DLL.NewProc("CreateFontW")
	procSetBkMode        = gdi32DLL.NewProc("SetBkMode")
	procSetTextColor     = gdi32DLL.NewProc("SetTextColor")

	procGetModuleHandleW   = kernel32MemDLL.NewProc("GetModuleHandleW")
	procGetProcAddress     = kernel32MemDLL.NewProc("GetProcAddress")
	procVirtualAllocEx     = kernel32MemDLL.NewProc("VirtualAllocEx")
	procVirtualFreeEx      = kernel32MemDLL.NewProc("VirtualFreeEx")
	procReadProcessMemory  = kernel32MemDLL.NewProc("ReadProcessMemory")
	procWriteProcessMemory = kernel32MemDLL.NewProc("WriteProcessMemory")

	procShellExecuteExW  = shell32DLL.NewProc("ShellExecuteExW")
	procSHGetFolderPathW = shell32DLL.NewProc("SHGetFolderPathW")

	dwmapiDLL                 = windows.NewLazySystemDLL("dwmapi.dll")
	procDwmGetWindowAttribute = dwmapiDLL.NewProc("DwmGetWindowAttribute")

	versionDLL                  = windows.NewLazySystemDLL("version.dll")
	procGetFileVersionInfoSizeW = versionDLL.NewProc("GetFileVersionInfoSizeW")
	procGetFileVersionInfoW     = versionDLL.NewProc("GetFileVersionInfoW")
	procVerQueryValueW          = versionDLL.NewProc("VerQueryValueW")

	ole32HunterDLL     = windows.NewLazySystemDLL("ole32.dll")
	procCoInitializeEx = ole32HunterDLL.NewProc("CoInitializeEx")
	procCoUninitialize = ole32HunterDLL.NewProc("CoUninitialize")

	// Allocate Win32 callbacks once per process so repeated Hunter Mode sessions never exhaust callback slots.
	hunterReticleCb   = syscall.NewCallback(hunterReticleWndProc)
	hunterTooltipCb   = syscall.NewCallback(hunterTooltipWndProc)
	hunterHighlightCb = syscall.NewCallback(hunterHighlightWndProc)
	hunterChildEnumCb = syscall.NewCallback(hunterChildEnumProc)

	hunterMu          sync.Mutex
	activeHunter      *hunterSession
	hunterClassesOnce sync.Once
	hunterClassErr    error
	uxThemeOnce       sync.Once
	uxSetAppModeAddr  uintptr
	uxFlushMenusAddr  uintptr
)

type winRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type winSize struct {
	CX int32
	CY int32
}

type blendFunction struct {
	BlendOp             byte
	BlendFlags          byte
	SourceConstantAlpha byte
	AlphaFormat         byte
}

type bitmapInfo32 struct {
	Header winBitmapInfoHeader
	Colors [1]uint32
}

type wndClassExW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type winMsg struct {
	Hwnd    uintptr
	Message uint32
	_pad0   uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      winPoint
	_pad1   uint32
}

type monitorInfo struct {
	CbSize    uint32
	RcMonitor winRect
	RcWork    winRect
	DwFlags   uint32
}

type paintStruct struct {
	Hdc         uintptr
	FErase      int32
	RcPaint     winRect
	FRestore    int32
	FIncUpdate  int32
	RgbReserved [32]byte
}

type lvItemW struct {
	Mask       uint32
	IItem      int32
	ISubItem   int32
	State      uint32
	StateMask  uint32
	_pad0      uint32
	PszText    uintptr
	CchTextMax int32
	IImage     int32
	LParam     uintptr
	IIndent    int32
	IGroupID   int32
	CColumns   uint32
	_pad1      uint32
	PuColumns  uintptr
	PiColFmt   uintptr
	IGroup     int32
	_pad2      uint32
}

type shellExecuteInfoW struct {
	CbSize         uint32
	FMask          uint32
	Hwnd           uintptr
	LpVerb         uintptr
	LpFile         uintptr
	LpParameters   uintptr
	LpDirectory    uintptr
	NShow          int32
	_pad0          uint32
	HInstApp       uintptr
	LpIDList       uintptr
	LpClass        uintptr
	HKeyClass      uintptr
	DwHotKey       uint32
	_pad1          uint32
	HIconOrMonitor uintptr
	HProcess       uintptr
}

type hunterTarget struct {
	Name         string
	ExePath      string
	ShortcutPath string
	Publisher    string
	WindowTitle  string
	WindowHwnd   uintptr
	PID          uint32
	IsDesktop    bool
}

type desktopIconRect struct {
	Index int32
	Rect  winRect
}

type desktopIconSnapshot struct {
	ListViewHwnd uintptr
	Items        []desktopIconRect
	TextCache    map[int32]string
}

type fileVersionMeta struct {
	ProductName string
	CompanyName string
}

type hunterStrings struct {
	TooltipTarget         string
	UnknownPublisher      string
	DesktopShortcut       string
	UninstallAndTrace     string
	StopAutoStarting      string
	KillProcess           string
	KillAndDelete         string
	OpenFolder            string
	SearchGoogle          string
	Properties            string
	RestoreSaken       string
	AlwaysOnTop           string
	ReticleOpacity        string
	HunterGuide           string
	ExitHunterMode        string
	ProtectedTitle        string
	ProtectedMsg          string
	KillConfirmTitle      string
	KillConfirmDelete     string
	KillSuccessMsg        string
	KillErrorTitle        string
	DeleteSuccessMsg      string
	StartupNoneMsg        string
	StartupAlreadyOff     string
	StartupStoppedMsg     string
	ActionErrorTitle      string
	PortableDisabledTitle string
	PortableDisabledMsg   string
}

type hunterSession struct {
	ctx        context.Context
	settingsMu sync.RWMutex
	settings   AppSettings
	strings    hunterStrings
	ownPID     uint32
	onEvent    func(HunterActionEvent)
	eventOnce  sync.Once
	readyCh    chan struct{}
	initErr    error

	reticleHwnd   uintptr
	tooltipHwnd   uintptr
	highlightHwnd uintptr

	hasPos      bool
	posX        int32
	posY        int32
	alwaysOnTop bool
	opacityPct  int

	dragging         bool
	dragMoved        bool
	downPt           winPoint
	dragStartX       int32
	dragStartY       int32
	dragLockedRing   bool
	highlightVisible bool
	highlightRect    winRect
	lastProbeAt      time.Time
	lastProbePt      winPoint
	currentTarget    *hunterTarget
	desktopSnap      *desktopIconSnapshot
	metaCache        map[string]fileVersionMeta
	lnkCache         map[string]string
	desktopDirs      []string

	tipLock    sync.RWMutex
	tipTarget  *hunterTarget
	tipVisible bool
	closing    bool
}

var hunterStringsByLocale = map[string]hunterStrings{
	"en": {
		TooltipTarget:         "Target",
		UnknownPublisher:      "Unknown publisher",
		DesktopShortcut:       "Desktop shortcut",
		UninstallAndTrace:     "Uninstall & Trace Leftovers",
		StopAutoStarting:      "Stop Auto Starting",
		KillProcess:           "Kill Process",
		KillAndDelete:         "Kill and Delete Binary",
		OpenFolder:            "Open Containing Folder",
		SearchGoogle:          "Search on Google",
		Properties:            "Properties",
		RestoreSaken:       "Restore Saken Uninstaller Window",
		AlwaysOnTop:           "Always on Top",
		ReticleOpacity:        "Reticle Opacity",
		HunterGuide:           "Target Lock Guide (Help)",
		ExitHunterMode:        "Exit Target Lock",
		ProtectedTitle:        "Protected Windows Component",
		ProtectedMsg:          "Cannot terminate or delete a protected Windows core binary:",
		KillConfirmTitle:      "Kill Process & Move Binary to Recycle Bin?",
		KillConfirmDelete:     "Saken Uninstaller will stop the running process and move this binary safely to the Recycle Bin:",
		KillSuccessMsg:        "Process terminated:",
		KillErrorTitle:        "Target Lock Action Failed",
		DeleteSuccessMsg:      "Binary moved to the Windows Recycle Bin.",
		StartupNoneMsg:        "No active Windows startup entry matched this executable.",
		StartupAlreadyOff:     "Auto-start is already disabled for:",
		StartupStoppedMsg:     "Disabled auto-starting for:",
		ActionErrorTitle:      "Action Failed",
		PortableDisabledTitle: "Portable App Cleanup Disabled",
		PortableDisabledMsg:   "Direct folder and leftover cleanup for portable apps (without a Windows Uninstall registry entry) is disabled in Options -> Target Lock.",
	},
	"es": {
		TooltipTarget:         "Objetivo",
		UnknownPublisher:      "Fabricante desconocido",
		DesktopShortcut:       "Acceso directo del Escritorio",
		UninstallAndTrace:     "Desinstalar y rastrear restos",
		StopAutoStarting:      "Detener inicio automático",
		KillProcess:           "Terminar proceso",
		KillAndDelete:         "Terminar y enviar binario a Papelera",
		OpenFolder:            "Abrir carpeta contenedora",
		SearchGoogle:          "Buscar en Google",
		Properties:            "Propiedades",
		RestoreSaken:       "Restaurar ventana de Saken Uninstaller",
		AlwaysOnTop:           "Siempre visible",
		ReticleOpacity:        "Opacidad de la mira",
		HunterGuide:           "Guía de Target Lock (Ayuda)",
		ExitHunterMode:        "Salir de Target Lock",
		ProtectedTitle:        "Componente protegido de Windows",
		ProtectedMsg:          "No se puede detener ni eliminar este binario crítico de Windows:",
		KillConfirmTitle:      "¿Matar y enviar binario a la Papelera?",
		KillConfirmDelete:     "Saken Uninstaller detendrá el proceso activo y enviará el ejecutable a la Papelera de Reciclaje:",
		KillSuccessMsg:        "Proceso terminado correctamente:",
		KillErrorTitle:        "Error de Target Lock",
		DeleteSuccessMsg:      "Binario enviado a la Papelera de Reciclaje.",
		StartupNoneMsg:        "No se encontró ninguna entrada activa de inicio automático para este ejecutable.",
		StartupAlreadyOff:     "El inicio automático ya se encuentra desactivado para:",
		StartupStoppedMsg:     "Se desactivó el inicio automático para:",
		ActionErrorTitle:      "No se pudo completar la acción",
		PortableDisabledTitle: "Limpieza de Apps Portables Desactivada",
		PortableDisabledMsg:   "La limpieza directa de carpetas y restos para apps portables (sin entrada de desinstalación en el Registro) está desactivada en Opciones -> Target Lock.",
	},
	"pt": {
		TooltipTarget:         "Alvo",
		UnknownPublisher:      "Editor desconhecido",
		DesktopShortcut:       "Atalho da Área de Trabalho",
		UninstallAndTrace:     "Desinstalar e rastrear sobras",
		StopAutoStarting:      "Desativar inicialização automática",
		KillProcess:           "Encerrar processo",
		KillAndDelete:         "Encerrar e mover binário para a Lixeira",
		OpenFolder:            "Abrir pasta do arquivo",
		SearchGoogle:          "Pesquisar no Google",
		Properties:            "Propriedades",
		RestoreSaken:       "Restaurar janela do Saken Uninstaller",
		AlwaysOnTop:           "Sempre no topo",
		ReticleOpacity:        "Opacidade da mira",
		HunterGuide:           "Guia do Target Lock (Ajuda)",
		ExitHunterMode:        "Sair do Target Lock",
		ProtectedTitle:        "Componente protegido do Windows",
		ProtectedMsg:          "Não é possível encerrar ou excluir este binário crítico do Windows:",
		KillConfirmTitle:      "Encerrar processo e mover binário para a Lixeira?",
		KillConfirmDelete:     "O Saken Uninstaller encerrará o processo ativo e moverá o executável com segurança para a Lixeira:",
		KillSuccessMsg:        "Processo encerrado:",
		KillErrorTitle:        "Falha na ação do Target Lock",
		DeleteSuccessMsg:      "Binário movido para a Lixeira do Windows.",
		StartupNoneMsg:        "Nenhuma entrada ativa de inicialização do Windows corresponde a este executável.",
		StartupAlreadyOff:     "A inicialização automática já está desativada para:",
		StartupStoppedMsg:     "Inicialização automática desativada para:",
		ActionErrorTitle:      "Falha na ação",
		PortableDisabledTitle: "Limpeza de apps portáteis desativada",
		PortableDisabledMsg:   "A limpeza direta de pastas e sobras para apps portáteis (sem entrada de desinstalação no Registro) está desativada em Opções -> Target Lock.",
	},
	"zh": {
		TooltipTarget:         "目标",
		UnknownPublisher:      "未知发布者",
		DesktopShortcut:       "桌面快捷方式",
		UninstallAndTrace:     "卸载并扫描残留",
		StopAutoStarting:      "禁用开机自启",
		KillProcess:           "结束进程",
		KillAndDelete:         "结束进程并删除程序文件",
		OpenFolder:            "打开所在文件夹",
		SearchGoogle:          "在 Google 中搜索",
		Properties:            "属性",
		RestoreSaken:       "恢复 Saken Uninstaller 窗口",
		AlwaysOnTop:           "窗口置顶",
		ReticleOpacity:        "准星透明度",
		HunterGuide:           "Target Lock 指南（帮助）",
		ExitHunterMode:        "退出 Target Lock",
		ProtectedTitle:        "受保护的 Windows 组件",
		ProtectedMsg:          "无法终止或删除受保护的 Windows 核心系统文件：",
		KillConfirmTitle:      "结束进程并将文件移至回收站？",
		KillConfirmDelete:     "Saken Uninstaller 将停止正在运行的进程，并安全地将此文件移至回收站：",
		KillSuccessMsg:        "已结束进程：",
		KillErrorTitle:        "Target Lock 操作失败",
		DeleteSuccessMsg:      "文件已移至 Windows 回收站。",
		StartupNoneMsg:        "未找到与此可执行文件匹配的活动 Windows 启动项。",
		StartupAlreadyOff:     "此程序的开机自启已被禁用：",
		StartupStoppedMsg:     "已禁用开机自启：",
		ActionErrorTitle:      "操作失败",
		PortableDisabledTitle: "便携版应用清理已禁用",
		PortableDisabledMsg:   "针对便携版应用（无 Windows 卸载注册表项）的直接文件夹与残留清理已在“选项 -> Target Lock”中禁用。",
	},
	"ja": {
		TooltipTarget:         "ターゲット",
		UnknownPublisher:      "不明な発行元",
		DesktopShortcut:       "デスクトップ ショートカット",
		UninstallAndTrace:     "アンインストールして残留物をスキャン",
		StopAutoStarting:      "自動起動を停止",
		KillProcess:           "プロセスを終了",
		KillAndDelete:         "プロセス終了とバイナリ削除",
		OpenFolder:            "保存先フォルダーを開く",
		SearchGoogle:          "Google で検索",
		Properties:            "プロパティ",
		RestoreSaken:       "Saken Uninstaller ウィンドウを復元",
		AlwaysOnTop:           "常に手前に表示",
		ReticleOpacity:        "照準の不透明度",
		HunterGuide:           "Target Lock ガイド（ヘルプ）",
		ExitHunterMode:        "Target Lock を終了",
		ProtectedTitle:        "保護された Windows コンポーネント",
		ProtectedMsg:          "保護された Windows コア バイナリは終了または削除できません:",
		KillConfirmTitle:      "プロセスを終了してバイナリをごみ箱へ移動しますか？",
		KillConfirmDelete:     "Saken Uninstaller は実行中のプロセスを停止し、このバイナリを安全にごみ箱へ移動します:",
		KillSuccessMsg:        "プロセスを終了しました:",
		KillErrorTitle:        "Target Lock の操作に失敗しました",
		DeleteSuccessMsg:      "バイナリを Windows のごみ箱に移動しました。",
		StartupNoneMsg:        "この実行ファイルに一致する有効な Windows スタートアップ項目が見つかりませんでした。",
		StartupAlreadyOff:     "次の項目の自動起動はすでに無効です:",
		StartupStoppedMsg:     "自動起動を無効にしました:",
		ActionErrorTitle:      "操作に失敗しました",
		PortableDisabledTitle: "ポータブルアプリのクリーンアップは無効です",
		PortableDisabledMsg:   "ポータブルアプリ（Windows アンインストール レジストリ項目がないアプリ）のフォルダーおよび残留物の直接削除は、「オプション -> Target Lock」で無効になっています。",
	},
	"ru": {
		TooltipTarget:         "Цель",
		UnknownPublisher:      "Неизвестный издатель",
		DesktopShortcut:       "Ярлык рабочего стола",
		UninstallAndTrace:     "Удалить и найти остатки",
		StopAutoStarting:      "Отключить автозапуск",
		KillProcess:           "Завершить процесс",
		KillAndDelete:         "Завершить и удалить файл",
		OpenFolder:            "Открыть папку с файлом",
		SearchGoogle:          "Найти в Google",
		Properties:            "Свойства",
		RestoreSaken:       "Восстановить окно Saken Uninstaller",
		AlwaysOnTop:           "Поверх всех окон",
		ReticleOpacity:        "Прозрачность прицела",
		HunterGuide:           "Справка по Target Lock",
		ExitHunterMode:        "Выйти из Target Lock",
		ProtectedTitle:        "Защищённый компонент Windows",
		ProtectedMsg:          "Невозможно завершить или удалить защищённый системный файл Windows:",
		KillConfirmTitle:      "Завершить процесс и переместить файл в Корзину?",
		KillConfirmDelete:     "Saken Uninstaller остановит запущенный процесс и безопасно переместит файл в Корзину:",
		KillSuccessMsg:        "Процесс завершён:",
		KillErrorTitle:        "Ошибка Target Lock",
		DeleteSuccessMsg:      "Файл перемещён в Корзину Windows.",
		StartupNoneMsg:        "Не найдена активная запись автозагрузки Windows для этого файла.",
		StartupAlreadyOff:     "Автозапуск уже отключён для:",
		StartupStoppedMsg:     "Автозапуск отключён для:",
		ActionErrorTitle:      "Ошибка выполнения",
		PortableDisabledTitle: "Очистка портативных программ отключена",
		PortableDisabledMsg:   "Прямая очистка папок и остатков для портативных программ (без записи удаления в реестре) отключена в «Параметры -> Target Lock».",
	},
}

func getHunterStrings(lang string) hunterStrings {
	if s, ok := hunterStringsByLocale[NormalizeLanguage(lang)]; ok {
		return s
	}
	return hunterStringsByLocale["en"]
}

func sendMessageTimeout(hwnd uintptr, msg uintptr, wParam, lParam uintptr, timeoutMs uint32) (uintptr, bool) {
	if hwnd == 0 {
		return 0, false
	}
	var result uintptr
	ok, _, _ := procSendMessageTimeoutW.Call(
		hwnd,
		msg,
		wParam,
		lParam,
		smtoAbortIfHung,
		uintptr(timeoutMs),
		uintptr(unsafe.Pointer(&result)),
	)
	return result, ok != 0
}

func startHunterMode(ctx context.Context, settings AppSettings, onEvent func(HunterActionEvent)) error {
	hunterMu.Lock()
	if existing := activeHunter; existing != nil {
		if existing.reticleHwnd != 0 {
			hwnd := existing.reticleHwnd
			zOrder := existing.currentZOrder()
			hunterMu.Unlock()
			_, _, _ = procSetWindowPos.Call(hwnd, zOrder, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate|swpShowWindow)
			return nil
		}
		readyCh := existing.readyCh
		hunterMu.Unlock()
		if readyCh != nil {
			<-readyCh
		}
		hunterMu.Lock()
		if activeHunter == existing && existing.reticleHwnd != 0 {
			hwnd := existing.reticleHwnd
			zOrder := existing.currentZOrder()
			hunterMu.Unlock()
			_, _, _ = procSetWindowPos.Call(hwnd, zOrder, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate|swpShowWindow)
			return nil
		}
		err := existing.initErr
		hunterMu.Unlock()
		if err != nil {
			return err
		}
		return nil
	}

	opacity := settings.HunterOpacity
	if opacity != 100 && opacity != 75 && opacity != 50 {
		opacity = 100
	}

	session := &hunterSession{
		ctx:         ctx,
		settings:    settings,
		strings:     getHunterStrings(settings.Language),
		ownPID:      uint32(os.Getpid()),
		onEvent:     onEvent,
		readyCh:     make(chan struct{}),
		hasPos:      settings.HunterHasPos,
		posX:        int32(settings.HunterPosX),
		posY:        int32(settings.HunterPosY),
		alwaysOnTop: settings.HunterAlwaysOnTop,
		opacityPct:  opacity,
		metaCache:   make(map[string]fileVersionMeta),
		lnkCache:    make(map[string]string),
		desktopDirs: collectDesktopDirectories(),
	}
	activeHunter = session
	hunterMu.Unlock()

	go session.runLoop()
	<-session.readyCh
	return session.initErr
}

func stopHunterMode() {
	hunterMu.Lock()
	session := activeHunter
	var hwnd uintptr
	if session != nil {
		hwnd = session.reticleHwnd
	}
	hunterMu.Unlock()

	if hwnd != 0 {
		_, _, _ = procPostMessageW.Call(hwnd, uintptr(wmClose), 0, 0)
	}
}

func currentHunterSession() *hunterSession {
	hunterMu.Lock()
	defer hunterMu.Unlock()
	return activeHunter
}

func (s *hunterSession) getSettings() AppSettings {
	s.settingsMu.RLock()
	defer s.settingsMu.RUnlock()
	return s.settings
}

func (s *hunterSession) getStrings() hunterStrings {
	s.settingsMu.RLock()
	defer s.settingsMu.RUnlock()
	return s.strings
}

func (s *hunterSession) getTooltipHwnd() uintptr {
	hunterMu.Lock()
	defer hunterMu.Unlock()
	return s.tooltipHwnd
}

func updateActiveHunterSettings(settings AppSettings) {
	hunterMu.Lock()
	session := activeHunter
	hunterMu.Unlock()
	if session == nil {
		return
	}
	session.settingsMu.Lock()
	session.settings = settings
	session.strings = getHunterStrings(settings.Language)
	session.settingsMu.Unlock()
	if !settings.HunterShowTooltip {
		session.hideTooltip()
	}
}

func (s *hunterSession) emitOnce(ev HunterActionEvent) {
	if s.onEvent == nil {
		return
	}
	s.eventOnce.Do(func() {
		go s.onEvent(ev)
	})
}

func (s *hunterSession) emitLive(ev HunterActionEvent) {
	if s.onEvent == nil {
		return
	}
	go s.onEvent(ev)
}

func (s *hunterSession) currentZOrder() uintptr {
	if s.alwaysOnTop {
		return hwndTopMost
	}
	return hwndNoTopMost
}

func (s *hunterSession) currentExStyle(transparent bool) uintptr {
	style := wsExToolWindow | wsExLayered
	if s.alwaysOnTop {
		style |= wsExTopMost
	}
	if transparent {
		style |= wsExTransparent
	}
	return style
}

func (s *hunterSession) persistPrefs() {
	prefs := HunterPrefs{
		HasPos:      s.hasPos,
		PosX:        int(s.posX),
		PosY:        int(s.posY),
		AlwaysOnTop: s.alwaysOnTop,
		Opacity:     s.opacityPct,
	}
	s.emitLive(HunterActionEvent{
		Action: "prefs",
		Prefs:  &prefs,
	})
}

func opacityPercentToAlpha(pct int) byte {
	switch pct {
	case 50:
		return 128
	case 75:
		return 191
	default:
		return 255
	}
}

func escapeWin32MenuLabel(label string) string {
	return strings.ReplaceAll(label, "&", "&&")
}

func primaryScreenWidth() int32 {
	w, _, _ := procGetSystemMetrics.Call(smCxScreen)
	if w == 0 {
		return 1280
	}
	return int32(w)
}

func virtualScreenBounds() winRect {
	vx, _, _ := procGetSystemMetrics.Call(smXVirtual)
	vy, _, _ := procGetSystemMetrics.Call(smYVirtual)
	vw, _, _ := procGetSystemMetrics.Call(smCxVirtual)
	vh, _, _ := procGetSystemMetrics.Call(smCyVirtual)
	if vw > 0 && vh > 0 {
		return winRect{
			Left:   int32(vx),
			Top:    int32(vy),
			Right:  int32(vx) + int32(vw),
			Bottom: int32(vy) + int32(vh),
		}
	}
	sw, _, _ := procGetSystemMetrics.Call(smCxScreen)
	sh, _, _ := procGetSystemMetrics.Call(smCyScreen)
	if sw == 0 {
		sw = 1920
	}
	if sh == 0 {
		sh = 1080
	}
	return winRect{Left: 0, Top: 0, Right: int32(sw), Bottom: int32(sh)}
}

func clampReticlePosition(x, y int32, hasSaved bool, primaryW int32, bounds winRect) (int32, int32) {
	if !hasSaved {
		x = primaryW - hunterIconMargin
		y = hunterIdleY
	}
	maxX := bounds.Right - hunterReticleSize
	maxY := bounds.Bottom - hunterReticleSize
	if maxX < bounds.Left {
		maxX = bounds.Left
	}
	if maxY < bounds.Top {
		maxY = bounds.Top
	}
	if x < bounds.Left {
		x = bounds.Left
	} else if x > maxX {
		x = maxX
	}
	if y < bounds.Top {
		y = bounds.Top
	} else if y > maxY {
		y = maxY
	}
	return x, y
}

func enableNativeDarkMenus(theme string) {
	uxThemeOnce.Do(func() {
		mod, err := windows.LoadLibraryEx("uxtheme.dll", 0, windows.LOAD_LIBRARY_SEARCH_SYSTEM32)
		if err != nil || mod == 0 {
			return
		}
		// Ordinals 135 (SetPreferredAppMode) & 136 (FlushMenuThemes) on Windows 10 1903+ / Windows 11.
		uxSetAppModeAddr, _, _ = procGetProcAddress.Call(uintptr(mod), 135)
		uxFlushMenusAddr, _, _ = procGetProcAddress.Call(uintptr(mod), 136)
	})
	if uxSetAppModeAddr == 0 {
		return
	}
	var mode uintptr = 2 // ForceDark so Win32 popup menus match Saken's dark aesthetic
	if strings.EqualFold(strings.TrimSpace(theme), "light") {
		mode = 1 // AllowDark / default light following system
	}
	_, _, _ = syscall.SyscallN(uxSetAppModeAddr, mode)
	if uxFlushMenusAddr != 0 {
		_, _, _ = syscall.SyscallN(uxFlushMenusAddr)
	}
}

func ensureHunterWindowClasses(hInst uintptr) error {
	hunterClassesOnce.Do(func() {
		retClassName, _ := syscall.UTF16PtrFromString(hunterClassReticle)
		tipClassName, _ := syscall.UTF16PtrFromString(hunterClassTooltip)
		hlClassName, _ := syscall.UTF16PtrFromString(hunterClassHighlight)
		cursor, _, _ := procLoadCursorW.Call(0, idcHand)

		retCls := wndClassExW{
			CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			Style:         csDblClks,
			LpfnWndProc:   hunterReticleCb,
			HInstance:     hInst,
			HCursor:       cursor,
			LpszClassName: retClassName,
		}
		if atom, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&retCls))); atom == 0 {
			if errno, ok := err.(syscall.Errno); !ok || errno != 1410 {
				hunterClassErr = fmt.Errorf("RegisterClassExW reticle failed: %w", err)
				return
			}
		}

		tipCls := wndClassExW{
			CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			LpfnWndProc:   hunterTooltipCb,
			HInstance:     hInst,
			LpszClassName: tipClassName,
		}
		if atom, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&tipCls))); atom == 0 {
			if errno, ok := err.(syscall.Errno); !ok || errno != 1410 {
				hunterClassErr = fmt.Errorf("RegisterClassExW tooltip failed: %w", err)
				return
			}
		}

		hlCls := wndClassExW{
			CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			LpfnWndProc:   hunterHighlightCb,
			HInstance:     hInst,
			LpszClassName: hlClassName,
		}
		if atom, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&hlCls))); atom == 0 {
			if errno, ok := err.(syscall.Errno); !ok || errno != 1410 {
				hunterClassErr = fmt.Errorf("RegisterClassExW highlight failed: %w", err)
				return
			}
		}
	})
	return hunterClassErr
}

func (s *hunterSession) runLoop() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	signalReady := func(err error) {
		hunterMu.Lock()
		s.initErr = err
		if err != nil && activeHunter == s {
			activeHunter = nil
		}
		hunterMu.Unlock()
		close(s.readyCh)
	}

	coHr, _, _ := procCoInitializeEx.Call(0, coinitApartment)
	if coHr == 0 || coHr == 1 {
		defer procCoUninitialize.Call()
	}

	enableNativeDarkMenus(s.getSettings().Theme)

	hInst, _, _ := procGetModuleHandleW.Call(0)
	if err := ensureHunterWindowClasses(hInst); err != nil {
		signalReady(err)
		return
	}

	bounds := virtualScreenBounds()
	s.posX, s.posY = clampReticlePosition(s.posX, s.posY, s.hasPos, primaryScreenWidth(), bounds)

	retClassPtr, _ := syscall.UTF16PtrFromString(hunterClassReticle)
	retTitlePtr, _ := syscall.UTF16PtrFromString("Saken Hunter Target")
	retHwnd, _, retErr := procCreateWindowExW.Call(
		s.currentExStyle(false),
		uintptr(unsafe.Pointer(retClassPtr)),
		uintptr(unsafe.Pointer(retTitlePtr)),
		wsPopup|wsVisible,
		uintptr(s.posX),
		uintptr(s.posY),
		hunterReticleSize,
		hunterReticleSize,
		0,
		0,
		hInst,
		0,
	)
	if retHwnd == 0 {
		signalReady(fmt.Errorf("CreateWindowExW reticle failed: %w", retErr))
		return
	}
	hunterMu.Lock()
	s.reticleHwnd = retHwnd
	hunterMu.Unlock()

	hlClassPtr, _ := syscall.UTF16PtrFromString(hunterClassHighlight)
	hlTitlePtr, _ := syscall.UTF16PtrFromString("Saken Hunter Highlight")
	hlHwnd, _, _ := procCreateWindowExW.Call(
		wsExTopMost|wsExToolWindow|wsExLayered|wsExTransparent|wsExNoActivate,
		uintptr(unsafe.Pointer(hlClassPtr)),
		uintptr(unsafe.Pointer(hlTitlePtr)),
		wsPopup,
		0,
		0,
		100,
		100,
		0,
		0,
		hInst,
		0,
	)
	if hlHwnd != 0 {
		s.highlightHwnd = hlHwnd
		_, _, _ = procSetLayeredWindowAttrs.Call(hlHwnd, uintptr(rgbColor(255, 0, 255)), 255, lwaColorKey)
	}

	tipClassPtr, _ := syscall.UTF16PtrFromString(hunterClassTooltip)
	tipTitlePtr, _ := syscall.UTF16PtrFromString("Saken Hunter Tooltip")
	tipHwnd, _, _ := procCreateWindowExW.Call(
		wsExTopMost|wsExToolWindow|wsExLayered|wsExTransparent|wsExNoActivate,
		uintptr(unsafe.Pointer(tipClassPtr)),
		uintptr(unsafe.Pointer(tipTitlePtr)),
		wsPopup,
		0,
		0,
		hunterTooltipW,
		hunterTooltipH,
		0,
		0,
		hInst,
		0,
	)
	if tipHwnd != 0 {
		hunterMu.Lock()
		s.tooltipHwnd = tipHwnd
		hunterMu.Unlock()
		_, _, _ = procSetLayeredWindowAttrs.Call(tipHwnd, 0, 245, lwaAlpha)
	}

	s.updateReticleSurface(false)
	_, _, _ = procSetWindowPos.Call(retHwnd, s.currentZOrder(), uintptr(s.posX), uintptr(s.posY), hunterReticleSize, hunterReticleSize, swpNoActivate|swpShowWindow)

	doneLoop := make(chan struct{})
	defer close(doneLoop)
	if s.ctx != nil {
		go func() {
			select {
			case <-s.ctx.Done():
				_, _, _ = procPostMessageW.Call(retHwnd, uintptr(wmClose), 0, 0)
			case <-doneLoop:
			}
		}()
	}

	signalReady(nil)

	var msg winMsg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}

	hunterMu.Lock()
	curTip := s.tooltipHwnd
	curHL := s.highlightHwnd
	curRet := s.reticleHwnd
	s.tooltipHwnd = 0
	s.highlightHwnd = 0
	s.reticleHwnd = 0
	if activeHunter == s {
		activeHunter = nil
	}
	hunterMu.Unlock()

	if curTip != 0 {
		_, _, _ = procDestroyWindow.Call(curTip)
	}
	if curHL != 0 {
		_, _, _ = procDestroyWindow.Call(curHL)
	}
	if curRet != 0 {
		_, _, _ = procDestroyWindow.Call(curRet)
	}
}

func (s *hunterSession) closeAndExit() {
	if s.closing {
		return
	}
	s.closing = true
	s.endDragVisuals(false)
	s.emitOnce(HunterActionEvent{Action: "exit"})
	_, _, _ = procPostQuitMessage.Call(0)
}

func (s *hunterSession) closeWithUninstall(inspection TargetInspection) {
	if s.closing {
		return
	}
	s.closing = true
	s.endDragVisuals(false)
	copyInsp := inspection
	s.emitOnce(HunterActionEvent{
		Action:     "uninstall",
		Inspection: &copyInsp,
	})
	_, _, _ = procPostQuitMessage.Call(0)
}

func hunterReticleWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	s := currentHunterSession()
	if s == nil || (s.reticleHwnd != 0 && s.reticleHwnd != hwnd) {
		r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
		return r
	}

	switch msg {
	case wmSetCursor:
		cursorID := idcHand
		if s.dragging {
			cursorID = idcCross
		}
		cur, _, _ := procLoadCursorW.Call(0, cursorID)
		if cur != 0 {
			_, _, _ = procSetCursor.Call(cur)
			return 1
		}

	case wmLButtonDown:
		s.beginDrag(hwnd)
		return 0

	case wmMouseMove:
		if s.dragging {
			s.handleDragMove()
		}
		return 0

	case wmLButtonUp:
		if s.dragging {
			s.finishDragAndOpenMenu()
		}
		return 0

	case wmCaptureChanged:
		if s.dragging {
			s.cancelDrag()
		}
		return 0

	case wmLButtonDblClk:
		s.closeAndExit()
		return 0

	case wmRButtonUp:
		s.showIdleContextMenu()
		return 0

	case wmKeyDown:
		if wParam == 0x1B { // VK_ESCAPE
			if s.dragging {
				s.cancelDrag()
			} else {
				s.closeAndExit()
			}
			return 0
		}

	case wmClose:
		s.closeAndExit()
		return 0

	case wmDestroy:
		if !s.closing {
			s.closing = true
			s.emitOnce(HunterActionEvent{Action: "exit"})
			_, _, _ = procPostQuitMessage.Call(0)
		}
		return 0
	}

	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}

func hunterTooltipWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmEraseBkgnd:
		return 1
	case wmPaint:
		s := currentHunterSession()
		var ps paintStruct
		hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if hdc != 0 && s != nil {
			s.paintTooltip(hdc)
		}
		_, _, _ = procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}

func hunterHighlightWndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmEraseBkgnd:
		return 1
	case wmPaint:
		var ps paintStruct
		hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if hdc != 0 {
			var rc winRect
			_, _, _ = procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
			if rc.Right > rc.Left && rc.Bottom > rc.Top {
				keyBrush, _, _ := procCreateSolidBrush.Call(uintptr(rgbColor(255, 0, 255)))
				if keyBrush != 0 {
					_, _, _ = procFillRect.Call(hdc, uintptr(unsafe.Pointer(&rc)), keyBrush)
					_, _, _ = procDeleteObject.Call(keyBrush)
				}
				borderBrush, _, _ := procCreateSolidBrush.Call(uintptr(rgbColor(16, 185, 129)))
				if borderBrush != 0 {
					_, _, _ = procFrameRect.Call(hdc, uintptr(unsafe.Pointer(&rc)), borderBrush)
					inner := winRect{
						Left:   rc.Left + 1,
						Top:    rc.Top + 1,
						Right:  rc.Right - 1,
						Bottom: rc.Bottom - 1,
					}
					if inner.Right > inner.Left && inner.Bottom > inner.Top {
						_, _, _ = procFrameRect.Call(hdc, uintptr(unsafe.Pointer(&inner)), borderBrush)
					}
					_, _, _ = procDeleteObject.Call(borderBrush)
				}
			}
		}
		_, _, _ = procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return r
}
