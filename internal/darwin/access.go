//go:build darwin && !ios

package darwin

import (
	"slices"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf16"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"

	"github.com/egoist/mygo/internal/platform"
)

// VoiceOver and other assistive technology see the content of a surface
// as NSAccessibilityElements, one per node of the content's accessibility
// tree, which the surface view contains. Elements are kept from update to
// update by node ID, so that VoiceOver's cursor stays on them, and only
// what changed is set again. The content describes frames once AppKit
// first asks the view for its children. Lists are tables of rows, as AppKit's
// own lists, and VoiceOver reads their rows "row 5 of 10,000" from their
// index among all of their table's (AXIndex) and how many it has
// (AXRowCount), rather than from the rows built, as a list builds only those
// in view; the table says which rows show (AXVisibleRows) and which are
// chosen (AXSelectedRows). What is in a scroll container takes
// AXScrollToVisible.

// accessElement is the element of a node.
type accessElement struct {
	obj      id // MyGoAccessibilityElement, owned
	s        *surface
	node     platform.AccessNode
	parent   id
	children []uint64
	// webView is the web view whose page is the first child.
	webView *window
	// chosen are the rows of a list or table that are chosen, and count
	// its rows, built or not.
	chosen []uint64
	count  int
	// chosenCells are the cells of a table that are chosen, and linked
	// the elements the element controls (AXLinkedUIElements).
	chosenCells []uint64
	linked      []id
	// cellRow says a row is chosen as it holds a chosen cell, and at
	// where a cell is in its table, its row and column from 1, 0 where
	// unknown, and how many rows and columns it covers.
	cellRow bool
	at      [4]int
	// headers are the column headers of a table, and header that of a
	// cell's column (AXColumnHeaderUIElements).
	headers []uint64
	header  uint64
	// tabs are the tabs of a RoleTabList, and activeTab the chosen one.
	tabs      []uint64
	activeTab uint64
	// visibleRows are the visible rows of a list, table or outline.
	visibleRows []uint64
}

var (
	accessOnce sync.Once
	// accessActive records that assistive technology has queried any surface
	// in this process, so secondary windows enable accessibility on their
	// first frame instead of returning an empty AX tree on first query.
	accessActive atomic.Bool
	// accessReleased records that a surface stopped describing its frames
	// as no assistive technology was left: the next frame there is one
	// again starts them again (frameNow).
	accessReleased atomic.Bool
	// accessLast is when assistive technology last asked about a surface
	// or one of its elements, or was last found to be there, as
	// accessNow's nanoseconds: of the process, as accessActive is, so that
	// the windows it has describing their frames stop together.
	accessLast     atomic.Int64
	postAccessNote uintptr // NSAccessibilityPostNotification
	// postAccessInfo is NSAccessibilityPostNotificationWithUserInfo.
	postAccessInfo uintptr
	// actionDescription is NSAccessibilityActionDescription.
	actionDescription uintptr
	msgPointToPoint   func(obj id, sel objc.SEL, p NSPoint) NSPoint
)

func loadAccess() {
	accessOnce.Do(func() {
		postAccessNote = mustDlsym(libAppKit, "NSAccessibilityPostNotification")
		postAccessInfo = mustDlsym(libAppKit, "NSAccessibilityPostNotificationWithUserInfo")
		actionDescription = mustDlsym(libAppKit, "NSAccessibilityActionDescription")
		purego.RegisterFunc(&msgPointToPoint, msgSendAddr)
	})
}

// postNote posts an accessibility notification about obj.
func postNote(obj id, name string) {
	if obj != 0 {
		purego.SyscallN(postAccessNote, uintptr(obj), uintptr(nsString(name)))
	}
}

// announce asks VoiceOver to read text out, after what it is reading, or
// at once for an alert (NSAccessibilityAnnouncementRequestedNotification).
func announce(app id, text string, alert bool) {
	info := send(class("NSMutableDictionary"), "dictionary")
	send(info, "setObject:forKey:", uintptr(nsString(text)), uintptr(nsString("AXAnnouncementKey")))
	priority := 50 // NSAccessibilityPriorityMedium
	if alert {
		priority = 90 // NSAccessibilityPriorityHigh, which interrupts
	}
	send(info, "setObject:forKey:", uintptr(nsNumberInt(priority)), uintptr(nsString("AXPriorityKey")))
	purego.SyscallN(postAccessInfo, uintptr(app), uintptr(nsString("AXAnnouncementRequested")), uintptr(info))
}

// postSelectionChange tells VoiceOver that the selection of the text
// field obj moved, and how (AXSelectedTextChanged with WebKit's keys):
// without them VoiceOver reads the line the caret went to only once it
// polls the field, a second or so later.
func postSelectionChange(obj id, c platform.TextSelectionChange) {
	if obj == 0 {
		return
	}
	info := send(class("NSMutableDictionary"), "dictionary")
	for _, kv := range []struct {
		key   string
		value int
	}{{"AXTextStateChangeType", c.Type}, {"AXTextSelectionDirection", c.Direction}, {"AXTextSelectionGranularity", c.Granularity}} {
		send(info, "setObject:forKey:", uintptr(nsNumberInt(kv.value)), uintptr(nsString(kv.key)))
	}
	send(info, "setObject:forKey:", uintptr(nsBool(false)), uintptr(nsString("AXTextSelectionChangedFocus")))
	send(info, "setObject:forKey:", uintptr(obj), uintptr(nsString("AXTextChangeElement")))
	purego.SyscallN(postAccessInfo, uintptr(obj), uintptr(nsString("AXSelectedTextChanged")), uintptr(info))
}

// accessRoles are the roles and subroles of node roles.
var accessRoles = map[platform.AccessRole][2]string{
	platform.RoleGroup:        {"AXGroup", ""},
	platform.RoleText:         {"AXStaticText", ""},
	platform.RoleButton:       {"AXButton", ""},
	platform.RoleLink:         {"AXLink", ""},
	platform.RoleCheckBox:     {"AXCheckBox", ""},
	platform.RoleRadio:        {"AXRadioButton", ""},
	platform.RoleSwitch:       {"AXCheckBox", "AXSwitch"},
	platform.RoleSlider:       {"AXSlider", ""},
	platform.RoleProgress:     {"AXProgressIndicator", ""},
	platform.RoleTextField:    {"AXTextField", ""},
	platform.RoleImage:        {"AXImage", ""},
	platform.RoleList:         {"AXTable", ""},
	platform.RoleScroll:       {"AXScrollArea", ""},
	platform.RoleDialog:       {"AXGroup", "AXDialog"},
	platform.RolePopup:        {"AXPopover", ""},
	platform.RoleTooltip:      {"AXHelpTag", ""},
	platform.RolePopUpButton:  {"AXPopUpButton", ""},
	platform.RoleTabList:      {"AXTabGroup", ""},
	platform.RoleTab:          {"AXRadioButton", "AXTabButton"},
	platform.RoleSplitter:     {"AXSplitter", ""},
	platform.RoleStatus:       {"AXGroup", "AXApplicationStatus"},
	platform.RoleTable:        {"AXTable", ""},
	platform.RoleRow:          {"AXRow", "AXTableRow"},
	platform.RoleCell:         {"AXCell", ""},
	platform.RoleColumnHeader: {"AXCell", ""},
	platform.RoleTree:         {"AXOutline", ""},
	platform.RoleTreeItem:     {"AXRow", "AXOutlineRow"},
	platform.RoleListItem:     {"AXRow", "AXTableRow"},
	platform.RoleMenuButton:   {"AXMenuButton", ""},
	platform.RoleToolbar:      {"AXToolbar", ""},
	platform.RoleRadioGroup:   {"AXRadioGroup", ""},
	platform.RoleToggleButton: {"AXCheckBox", "AXToggle"},
	platform.RoleComboBox:     {"AXComboBox", ""},
	platform.RoleDisclosure:   {"AXDisclosureTriangle", ""},
	platform.RoleMeter:        {"AXLevelIndicator", ""},
	platform.RoleStepper:      {"AXIncrementor", ""},
	platform.RoleColorWell:    {"AXColorWell", ""},
	platform.RoleAlertDialog:  {"AXGroup", "AXApplicationAlertDialog"},
	platform.RoleMenu:         {"AXMenu", ""},
	platform.RoleMenuBar:      {"AXMenuBar", ""},
	// AppKit's items show a choice with a mark (AXMenuItemMarkChar).
	platform.RoleMenuItem:         {"AXMenuItem", ""},
	platform.RoleMenuItemCheckBox: {"AXMenuItem", ""},
	platform.RoleMenuItemRadio:    {"AXMenuItem", ""},
	// WebKit's headings, whose value is their level, and landmarks.
	platform.RoleHeading:    {"AXHeading", ""},
	platform.RoleNavigation: {"AXGroup", "AXLandmarkNavigation"},
	platform.RoleRegion:     {"AXGroup", "AXLandmarkRegion"},
	platform.RoleSearch:     {"AXGroup", "AXLandmarkSearch"},
	// The other landmarks, as WebKit's.
	platform.RoleMain:          {"AXGroup", "AXLandmarkMain"},
	platform.RoleBanner:        {"AXGroup", "AXLandmarkBanner"},
	platform.RoleContentInfo:   {"AXGroup", "AXLandmarkContentInfo"},
	platform.RoleComplementary: {"AXGroup", "AXLandmarkComplementary"},
	platform.RoleForm:          {"AXGroup", "AXLandmarkForm"},
	// An article, as WebKit's.
	platform.RoleArticle: {"AXGroup", "AXDocumentArticle"},
	// Live regions, as WebKit's, and a rule, as WebKit's separator.
	platform.RoleLog:       {"AXGroup", "AXApplicationLog"},
	platform.RoleTimer:     {"AXGroup", "AXApplicationTimer"},
	platform.RoleAlert:     {"AXGroup", "AXApplicationAlert"},
	platform.RoleSeparator: {"AXSplitter", ""},
	platform.RoleRowHeader: {"AXCell", ""},
	// Grids and tree grids are tables, as WebKit's.
	platform.RoleGrid:     {"AXTable", ""},
	platform.RoleTreeGrid: {"AXTable", ""},
	// Content removed and added, as WebKit's del and ins.
	platform.RoleDeletion:  {"AXGroup", "AXDeleteStyleGroup"},
	platform.RoleInsertion: {"AXGroup", "AXInsertStyleGroup"},
	// A tab panel is a group, which its role description names.
	platform.RoleTabPanel: {"AXGroup", ""},
}

// orientation returns the NSAccessibilityOrientation of a node, as
// aria-orientation: Vertical (1) or Horizontal (2) where the node says,
// else Horizontal for a slider or a rule, inferred from bounds for a
// splitter (Vertical when H >= W, else Horizontal), Unknown (0) for others.
func orientation(n platform.AccessNode) int {
	switch {
	case n.States&platform.AccessVertical != 0:
		return 1
	case n.States&platform.AccessHorizontal != 0, n.Role == platform.RoleSlider || n.Role == platform.RoleSeparator:
		return 2
	case n.Role == platform.RoleSplitter:
		if n.Bounds.H >= n.Bounds.W {
			return 1
		}
		return 2
	}
	return 0
}

// rangedValue reports whether a node carries an active numeric range:
// splitters without an explicit range (Max <= Min) omit range attributes.
func rangedValue(n platform.AccessNode) bool {
	return n.Role.Ranged() && (n.Role != platform.RoleSplitter || n.Max > n.Min)
}

func rectsIntersect(a, b platform.RectF) bool {
	return a.X < b.X+b.W && a.X+a.W > b.X && a.Y < b.Y+b.H && a.Y+a.H > b.Y
}

func scrollClipBounds(nodes []platform.AccessNode, idx int) []platform.RectF {
	var clips []platform.RectF
	for p := idx; p >= 0 && p < len(nodes); p = nodes[p].Parent {
		if nodes[p].Role == platform.RoleScroll && nodes[p].Bounds.W > 0 && nodes[p].Bounds.H > 0 {
			clips = append(clips, nodes[p].Bounds)
		}
	}
	return clips
}

func (s *surface) elementObjs(ids []uint64) []id {
	objs := make([]id, 0, len(ids))
	for _, cid := range ids {
		if c := s.elements[cid]; c != nil {
			objs = append(objs, c.obj)
		}
	}
	return objs
}

func (s *surface) collectTabs(children []uint64, tabIDs *[]uint64, activeTab *uint64) {
	for _, cid := range children {
		c := s.elements[cid]
		if c == nil {
			continue
		}
		switch c.node.Role {
		case platform.RoleTabList:
			continue
		case platform.RoleTab:
			*tabIDs = append(*tabIDs, cid)
			if *activeTab == 0 && c.node.States&platform.AccessChecked != 0 {
				*activeTab = cid
			}
		default:
			s.collectTabs(c.children, tabIDs, activeTab)
		}
	}
}

func (el *accessElement) visibleChildObjs() []id {
	sb := el.node.Bounds
	hasScrollBounds := sb.W > 0 && sb.H > 0
	objs := make([]id, 0, len(el.children))
	for _, cid := range el.children {
		c := el.s.elements[cid]
		if c == nil || c.node.States&platform.AccessOffscreen != 0 {
			continue
		}
		cb := c.node.Bounds
		if hasScrollBounds && cb.W > 0 && cb.H > 0 && !rectsIntersect(cb, sb) {
			continue
		}
		objs = append(objs, c.obj)
	}
	return objs
}

// errorMessages reports whether a node points at the elements holding its
// error (AXErrorMessageElements, aria-errormessage): only while invalid.
func errorMessages(n platform.AccessNode) bool {
	return len(n.ErrorMessage) > 0 && n.States&platform.AccessInvalid != 0
}

// menuItem reports whether nodes of a role are items of a menu.
func menuItem(r platform.AccessRole) bool {
	return r == platform.RoleMenuItem || r == platform.RoleMenuItemCheckBox || r == platform.RoleMenuItemRadio
}

// markChar returns the mark an item of a menu shows for its choice, as
// AppKit's: a check mark when on, a dash when mixed, none otherwise.
func markChar(n platform.AccessNode) string {
	switch {
	case !menuItem(n.Role):
	case n.States&platform.AccessMixed != 0:
		return "-"
	case n.States&platform.AccessChecked != 0:
		return "✓"
	}
	return ""
}

// chooses reports whether a node is the row of a list, a table or an
// outline that its list chooses, or a cell of a table chosen or not, as
// ARIA's gridcells with aria-selected.
func chooses(n platform.AccessNode) bool {
	return (n.Role == platform.RoleListItem || n.Role == platform.RoleRow || n.Role == platform.RoleTreeItem || cell(n.Role)) && n.States&platform.AccessSelectable != 0
}

// sortStates are the orders a column's header says its table's rows are
// sorted in.
const sortStates = platform.AccessSortAscending | platform.AccessSortDescending | platform.AccessSortOther

// showsMenu reports whether a node opens a popup as it is pressed, which
// AXShowMenu does, as WebKit's elements with aria-haspopup.
func showsMenu(n platform.AccessNode) bool {
	return n.HasPopup != platform.PopupNone && n.Actions&platform.ActionPress != 0
}

// cell reports whether nodes of a role are cells of a table, headers
// included.
func cell(r platform.AccessRole) bool {
	return r == platform.RoleCell || r == platform.RoleColumnHeader || r == platform.RoleRowHeader
}

// placeCells tells the cells of a table's row where they are, the row
// from 1 or 0 for its header, as NSTableView's cells say
// (AXRowIndexRange, AXColumnIndexRange), the ranges as long as the rows
// and columns they cover (aria-rowspan, aria-colspan), and the header of
// their column among headers, and reports whether one of them is chosen.
// A cell is in the column the app gave it (aria-colindex), else in the
// one after those the cell before it covers.
func (s *surface) placeCells(row *accessElement, index int, headers []uint64) (chosen bool) {
	col := 1
	for _, cid := range row.children {
		c := s.elements[cid]
		if c == nil || !cell(c.node.Role) {
			continue
		}
		if c.node.ColIndex > 0 {
			col = c.node.ColIndex
		}
		r := index
		if c.node.RowIndex > 0 && index > 0 {
			r = c.node.RowIndex
		}
		c.header = 0
		if c.node.Role != platform.RoleColumnHeader {
			for _, h := range headers {
				if hc := s.elements[h]; hc != nil && hc.at[1] > 0 && hc.at[1] <= col && col < hc.at[1]+hc.at[3] {
					c.header = h
					break
				}
			}
		}
		if at := [4]int{r, col, max(c.node.RowSpan, 1), max(c.node.ColSpan, 1)}; c.at != at {
			if r > 0 && (c.at[0] != r || c.at[2] != at[2]) {
				send(c.obj, "setAccessibilityRowIndexRange:", uintptr(r-1), uintptr(at[2]))
			}
			if c.at[1] != col || c.at[3] != at[3] {
				send(c.obj, "setAccessibilityColumnIndexRange:", uintptr(col-1), uintptr(at[3]))
			}
			c.at = at
		}
		col += c.at[3]
		chosen = chosen || chooses(c.node) && c.node.States&platform.AccessChecked != 0
	}
	return chosen
}

// rowRole reports whether nodes of a role are rows of a list, a table or
// an outline.
func rowRole(r platform.AccessRole) bool {
	return r == platform.RoleRow || r == platform.RoleListItem || r == platform.RoleTreeItem
}

// ariaGrid returns the value of an attribute of a table's size or a row's
// or a cell's place in it that the app gave (aria-rowcount and the like),
// as WebKit gives them, 0 for none: a cell's row index is its row's unless
// it has one of its own.
func (el *accessElement) ariaGrid(attr string) int {
	n := &el.node
	switch attr {
	case "AXARIARowCount":
		if n.Role.Tabular() {
			return n.RowCount
		}
	case "AXARIAColumnCount":
		if n.Role.Tabular() {
			return n.ColCount
		}
	case "AXARIARowIndex":
		switch {
		case n.Role == platform.RoleRow:
			return n.RowIndex
		case cell(n.Role):
			if n.RowIndex > 0 {
				return n.RowIndex
			}
			if row := el.s.w.b.byAccess[el.parent]; row != nil && row.node.Role == platform.RoleRow {
				return row.node.RowIndex
			}
		}
	case "AXARIAColumnIndex":
		if cell(n.Role) {
			return n.ColIndex
		}
	}
	return 0
}

// ariaGridAttrs are the attributes ariaGrid answers.
var ariaGridAttrs = [...]string{"AXARIARowCount", "AXARIAColumnCount", "AXARIARowIndex", "AXARIAColumnIndex"}

// roleDescription is what the node's role is called: what the app says
// (aria-roledescription), else, for a role AppKit has no name for, the
// name WAI-ARIA gives it.
func roleDescription(n platform.AccessNode) string {
	switch {
	case n.RoleDescription != "":
		return n.RoleDescription
	case n.Role == platform.RoleTabPanel:
		return "tab panel"
	}
	return ""
}

func roleOf(n platform.AccessNode) (role, subrole string) {
	r := accessRoles[n.Role]
	role, subrole = r[0], r[1]
	if n.States&platform.AccessSegment != 0 {
		subrole = "AXSegment" // as NSSegmentedControl's
	}
	// The header of a column that sorts the rows, as NSTableHeaderView's
	// are: VoiceOver reads its sort direction.
	if n.Role == platform.RoleColumnHeader && (n.States&sortStates != 0 || n.Actions&platform.ActionPress != 0) {
		role, subrole = "AXButton", "AXSortButton"
	}
	if n.Role == platform.RoleTextField {
		switch {
		case n.States&platform.AccessSearch != 0:
			subrole = "AXSearchField"
		case n.States&platform.AccessPassword != 0:
			subrole = "AXSecureTextField"
		case n.States&platform.AccessMultiline != 0:
			role = "AXTextArea"
		}
	}
	return role, subrole
}

// expands reports whether a node opens and closes what it shows: the
// triggers of popups and disclosures, an item of a tree with children, or
// anything open.
func expands(n platform.AccessNode) bool {
	switch n.Role {
	case platform.RolePopUpButton, platform.RoleComboBox, platform.RoleDisclosure, platform.RoleMenuButton:
		return true
	}
	return n.States&(platform.AccessExpanded|platform.AccessExpandable) != 0
}

// titled reports whether elements of a role show their name as a title.
func titled(r platform.AccessRole) bool {
	switch r {
	case platform.RoleButton, platform.RoleLink, platform.RoleCheckBox, platform.RoleRadio, platform.RoleSwitch, platform.RolePopUpButton, platform.RoleTab,
		platform.RoleMenuButton, platform.RoleToggleButton, platform.RoleMenuItem, platform.RoleMenuItemCheckBox, platform.RoleMenuItemRadio:
		return true
	}
	return false
}

// secret reports whether n is a password field, whose text, as
// NSSecureTextField's, assistive technology never reads.
func secret(n platform.AccessNode) bool {
	return n.Role == platform.RoleTextField && n.States&platform.AccessPassword != 0
}

// textual reports whether elements of a role edit text: text fields and
// combo boxes.
func textual(r platform.AccessRole) bool {
	return r == platform.RoleTextField || r == platform.RoleComboBox
}

// toggle reports whether elements of a role have their state as their
// value.
func toggle(r platform.AccessRole) bool {
	switch r {
	case platform.RoleCheckBox, platform.RoleRadio, platform.RoleSwitch, platform.RoleTab, platform.RoleToggleButton:
		return true
	}
	return false
}

// valueText reports whether a node of a range has a text for its value, as
// aria-valuetext, which Core-AAM maps to AXValueDescription beside the
// number.
func valueText(n platform.AccessNode) bool { return rangedValue(n) && n.Value != "" }

// valueOf returns the value of a node as AppKit wants it: a number for
// toggles, disclosures and ranges, a string for texts.
func valueOf(n platform.AccessNode) id {
	switch {
	case n.Role == platform.RoleDisclosure:
		// 1 while open, as AppKit's disclosure triangles.
		return nsNumberInt(int(n.States&platform.AccessExpanded) / int(platform.AccessExpanded))
	case toggle(n.Role):
		v := 0
		switch {
		case n.States&platform.AccessMixed != 0:
			v = 2
		case n.States&platform.AccessChecked != 0:
			v = 1
		}
		return nsNumberInt(v)
	case rangedValue(n):
		if n.Now < n.Min {
			return 0 // a progress of unknown length
		}
		return msgFloatID(class("NSNumber"), sel("numberWithDouble:"), n.Now)
	case n.Role == platform.RoleText:
		return nsString(n.Label)
	case n.Role == platform.RoleHeading && n.Level > 0:
		return nsNumberInt(n.Level)
	}
	if n.Value != "" || textual(n.Role) {
		return nsString(n.Value)
	}
	return 0
}

// apply sets the properties of a node that changed, all of them for a new
// element, and reports whether its value changed.
func (el *accessElement) apply(n platform.AccessNode, fresh bool) (valueChanged bool) {
	o := el.node
	el.node = n
	obj := el.obj
	r, sr := roleOf(n)
	if or, osr := roleOf(o); fresh || r != or || sr != osr {
		send(obj, "setAccessibilityRole:", uintptr(nsString(r)))
		var sub id
		if sr != "" {
			sub = nsString(sr)
		}
		send(obj, "setAccessibilitySubrole:", uintptr(sub))
	}
	if fresh || n.Label != o.Label || n.Role != o.Role {
		// Controls show their name, which AppKit's own give as their
		// title; other elements are described by it.
		if titled(n.Role) {
			send(obj, "setAccessibilityTitle:", uintptr(nsString(n.Label)))
			send(obj, "setAccessibilityLabel:", 0)
		} else {
			send(obj, "setAccessibilityTitle:", 0)
			send(obj, "setAccessibilityLabel:", uintptr(nsString(n.Label)))
		}
	}
	if fresh || n.States&platform.AccessDisabled != o.States&platform.AccessDisabled {
		send(obj, "setAccessibilityEnabled:", boolArg(n.States&platform.AccessDisabled == 0))
	}
	// Only what opens says whether it is open, and what was open says it
	// closed: AppKit reports AXExpanded once it is set, and VoiceOver
	// then reads "collapsed" on lists and rows that never open.
	if was := !fresh && expands(o); expands(n) || was {
		if !was || n.States&platform.AccessExpanded != o.States&platform.AccessExpanded {
			send(obj, "setAccessibilityExpanded:", boolArg(n.States&platform.AccessExpanded != 0))
		}
	}
	if orient := orientation(n); orient != 0 && fresh || !fresh && orient != orientation(o) {
		send(obj, "setAccessibilityOrientation:", uintptr(orient))
	}
	if rangedValue(n) {
		if fresh || !rangedValue(o) || n.Min != o.Min || n.Max != o.Max {
			send(obj, "setAccessibilityMinValue:", uintptr(msgFloatID(class("NSNumber"), sel("numberWithDouble:"), n.Min)))
			send(obj, "setAccessibilityMaxValue:", uintptr(msgFloatID(class("NSNumber"), sel("numberWithDouble:"), n.Max)))
		}
	} else if !fresh && rangedValue(o) {
		send(obj, "setAccessibilityMinValue:", 0)
		send(obj, "setAccessibilityMaxValue:", 0)
	}
	// The state of a toggle is its value; a row's choice is not, which its
	// table tells (AXSelectedRowsChanged). RoleTabList's AXValue is its
	// active tab element, managed separately after children are synced.
	toggled := toggle(n.Role) && n.States&(platform.AccessChecked|platform.AccessMixed) != o.States&(platform.AccessChecked|platform.AccessMixed) ||
		n.Role == platform.RoleDisclosure && n.States&platform.AccessExpanded != o.States&platform.AccessExpanded
	if n.Role != platform.RoleTabList && (fresh || o.Role == platform.RoleTabList || n.Value != o.Value || n.Now != o.Now || toggled ||
		n.Role == platform.RoleText && n.Label != o.Label || n.Role == platform.RoleHeading && n.Level != o.Level) {
		send(obj, "setAccessibilityValue:", uintptr(valueOf(n)))
		valueChanged = !fresh
	}
	if n.Level > 0 && n.Role != platform.RoleHeading && (fresh || n.Level != o.Level) {
		// How deep the row of an outline is, from 0.
		send(obj, "setAccessibilityDisclosureLevel:", uintptr(n.Level-1))
	}
	if n.Role == platform.RoleTreeItem && (fresh || n.States&platform.AccessExpanded != o.States&platform.AccessExpanded) {
		send(obj, "setAccessibilityDisclosed:", boolArg(n.States&platform.AccessExpanded != 0))
	}
	if n.PosInSet > 0 && (fresh || n.PosInSet != o.PosInSet) {
		send(obj, "setAccessibilityIndex:", uintptr(n.PosInSet-1))
	} else if n.PosInSet == 0 && n.RowIndex > 0 && rowRole(n.Role) && (fresh || n.RowIndex != o.RowIndex || o.PosInSet != 0) {
		// The row of a grid built only where it shows, which says which
		// of all it is (aria-rowindex).
		send(obj, "setAccessibilityIndex:", uintptr(n.RowIndex-1))
	}
	if chooses(n) && (fresh || !chooses(o) || n.States&platform.AccessChecked != o.States&platform.AccessChecked) {
		send(obj, "setAccessibilitySelected:", boolArg(n.States&platform.AccessChecked != 0))
	}
	if n.Placeholder != o.Placeholder && (textual(n.Role) || o.Placeholder != "") {
		var p id
		if textual(n.Role) && n.Placeholder != "" {
			p = nsString(n.Placeholder)
		}
		send(obj, "setAccessibilityPlaceholderValue:", uintptr(p))
	}
	if (n.Role == platform.RoleColumnHeader || n.Role == platform.RoleRowHeader) && (fresh || n.States&sortStates != o.States&sortStates) {
		// NSAccessibilitySortDirection, Unknown for another order.
		dir := 0
		switch {
		case n.States&platform.AccessSortAscending != 0:
			dir = 1
		case n.States&platform.AccessSortDescending != 0:
			dir = 2
		}
		send(obj, "setAccessibilitySortDirection:", uintptr(dir))
	}
	if fresh || n.Description != o.Description {
		// AppKit's help, which it gives tooltips as.
		var d id
		if n.Description != "" {
			d = nsString(n.Description)
		}
		send(obj, "setAccessibilityHelp:", uintptr(d))
	}
	if textual(n.Role) && (fresh || n.Value != o.Value || n.SelStart != o.SelStart || n.SelEnd != o.SelEnd) {
		text := []rune(n.Value)
		a, b := max(0, min(n.SelStart, len(text))), max(0, min(n.SelEnd, len(text)))
		send(obj, "setAccessibilityNumberOfCharacters:", uintptr(units(text)))
		send(obj, "setAccessibilitySelectedTextRange:", uintptr(units(text[:a])), uintptr(units(text[a:max(a, b)])))
	}
	return valueChanged
}

// accessIdleTimeout is how long after the last query of assistive
// technology the surfaces stop describing their frames, if none is left
// (accessClients). A script or a tool that asks about a window and quits
// otherwise had every frame after it build its tree and compare it with
// the last for as long as the window lived.
const accessIdleTimeout = 15 * time.Second

// accessNow is the clock the idle timeout reads; tests replace it.
var accessNow = time.Now

// accessClients reports whether assistive technology may be waiting for
// notifications, which it does without asking anything: the surfaces keep
// describing their frames for it however long ago it asked. Tests replace
// it.
//
// AppKit does not tell who observes its notifications, but from macOS 27
// AXApplicationAccessibilityEnabled tells whether any process that asked
// the app for its accessibility is still there: VoiceOver, Switch Control
// and Voice Control, as Apple documents, and any client of the AXUIElement
// API, with an observer or without, until it quits. Before macOS 27
// nothing tells such a client from one that asked once and left (NSWorkspace
// knows of VoiceOver and Switch Control alone), so there may always be one.
var accessClients = func() bool {
	enabled := applicationAccessibilityEnabled()
	if enabled == 0 {
		return true
	}
	if r, _, _ := purego.SyscallN(enabled); byte(r) != 0 {
		return true
	}
	ws := send(class("NSWorkspace"), "sharedWorkspace")
	return sendBool(ws, "isVoiceOverEnabled") || sendBool(ws, "isSwitchControlEnabled")
}

// applicationAccessibilityEnabled returns the address of
// AXApplicationAccessibilityEnabled, or 0 before macOS 27.
var applicationAccessibilityEnabled = sync.OnceValue(func() uintptr {
	lib, err := purego.Dlopen("/System/Library/Frameworks/Accessibility.framework/Accessibility", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
	if err != nil {
		return 0
	}
	p, err := purego.Dlsym(lib, "AXApplicationAccessibilityEnabled")
	if err != nil {
		return 0
	}
	return p
})

// accessRequested starts the content describing its frames, the first
// time AppKit asks about the surface, and again once it stopped as no
// assistive technology was left (UpdateAccessibility); every query keeps
// it going.
func (s *surface) accessRequested() {
	accessLast.Store(accessNow().UnixNano())
	accessActive.Store(true)
	s.accessStart()
}

// accessStart starts the content describing its frames, without a query
// of the surface: as another surface of the process was asked about
// (frameNow), which is no reason to keep describing them later.
func (s *surface) accessStart() {
	if !s.accessOn {
		s.accessOn = true
		s.send(platform.SurfaceEvent{Kind: platform.AccessibilityOn})
	}
}

func (s *surface) UpdateAccessibility(tree *platform.AccessTree) {
	if tree == nil || s.w.closed || s.accessDead {
		return
	}
	if s.accessOn && !s.updating && accessNow().UnixNano()-accessLast.Load() > int64(accessIdleTimeout) {
		// Clients are asked about only once the timeout has passed, not
		// by every frame described before it.
		if accessClients() {
			accessLast.Store(accessNow().UnixNano())
		} else {
			// The elements stay as the last tree told them: the next query
			// has the content tell its tree at once (accessRequested), and
			// so does the next frame there is a client for, which then
			// hears of what changed meanwhile (frameNow). No surface
			// starts on its first frame before that (accessActive).
			s.accessOn = false
			accessActive.Store(false)
			accessReleased.Store(true)
			s.send(platform.SurfaceEvent{Kind: platform.AccessibilityOff})
			return
		}
	}
	// AppKit may synchronously reenter through an accessibility notification.
	// Finish one tree before applying the newest nested update: a nested
	// prune must not remove elements the outer transaction still uses.
	if s.updating {
		s.accessPending = tree
		return
	}
	defer func() { s.accessPending = nil }()
	for tree != nil && !s.w.closed && !s.accessDead {
		s.accessPending = nil
		s.updateAccessibility(tree)
		tree = s.accessPending
	}
}

func (s *surface) updateAccessibility(tree *platform.AccessTree) {
	loadAccess()
	withPool(func() {
		// Closing a window during a native callback releases its surface.
		// Keep the receivers alive until this transaction unwinds.
		view, win := retain(s.view), retain(s.w.win)
		defer release(view)
		defer release(win)
		s.updating = true
		defer func() {
			s.updating = false
			if s.accessDead {
				s.destroyAccess()
			}
		}()
		if s.elements == nil {
			s.elements = map[uint64]*accessElement{}
		}
		changed := false
		objs := make([]id, len(tree.Nodes))
		var valueChanged, busyChanged, titleChanged, expandedChanged, rowExpanded, rowCollapsed []id
		// Text fields whose selection alone moved, and how.
		type moved struct {
			obj id
			c   platform.TextSelectionChange
		}
		var selMoved []moved
		fresh := map[uint64]bool{}
		for i, n := range tree.Nodes {
			// VoiceOver reads no chosen state of a cell (AXSelected), nor
			// its change: a chosen cell says it after its name, as
			// VoiceOver's own "selected" follows a row's.
			if tree.Selected != "" && cell(n.Role) && chooses(n) && n.States&platform.AccessChecked != 0 {
				if n.Label == "" {
					n.Label = tree.Selected
				} else {
					n.Label += ", " + tree.Selected
				}
			}
			el := s.elements[n.ID]
			if el == nil {
				fresh[n.ID] = true
				el = &accessElement{obj: send(send(class("MyGoAccessibilityElement"), "alloc"), "init"), s: s}
				s.elements[n.ID] = el
				s.w.b.byAccess[el.obj] = el
				el.apply(n, true)
				changed = true
			} else {
				wasBusy := el.node.States & platform.AccessBusy
				o := &el.node
				if n.Label != o.Label {
					titleChanged = append(titleChanged, el.obj)
				}
				if n.States&platform.AccessExpanded != o.States&platform.AccessExpanded {
					if n.Role == platform.RoleTreeItem {
						if n.States&platform.AccessExpanded != 0 {
							rowExpanded = append(rowExpanded, el.obj)
						} else {
							rowCollapsed = append(rowCollapsed, el.obj)
						}
					} else if expands(n) {
						expandedChanged = append(expandedChanged, el.obj)
					}
				}
				if textual(n.Role) && textual(o.Role) && n.Value == o.Value && (n.SelStart != o.SelStart || n.SelEnd != o.SelEnd) {
					selMoved = append(selMoved, moved{el.obj, platform.SelectionChange(n.Value, o.SelStart, o.SelEnd, n.SelStart, n.SelEnd)})
				}
				if el.apply(n, false) {
					valueChanged = append(valueChanged, el.obj)
				}
				if n.States&platform.AccessBusy != wasBusy {
					busyChanged = append(busyChanged, el.obj)
				}
			}
			objs[i] = el.obj
		}
		if s.w.closed || s.accessDead {
			return
		}
		children := make([][]uint64, len(tree.Nodes))
		childObjs := make([][]id, len(tree.Nodes))
		var top []id
		for i, n := range tree.Nodes {
			if n.Parent < 0 || n.Parent >= len(tree.Nodes) {
				top = append(top, objs[i])
				continue
			}
			children[n.Parent] = append(children[n.Parent], n.ID)
			childObjs[n.Parent] = append(childObjs[n.Parent], objs[i])
		}
		grafted := map[*window]bool{}
		for i, n := range tree.Nodes {
			el := s.elements[n.ID]
			parent := s.view
			if n.Parent >= 0 && n.Parent < len(tree.Nodes) {
				parent = objs[n.Parent]
			}
			if el.parent != parent {
				el.parent = parent
				send(el.obj, "setAccessibilityParent:", uintptr(parent))
			}
			// The page of a web view is inside the element showing it.
			var web *window
			if v, ok := n.WebView.(*window); ok && v.host == s.w && !v.closed && !grafted[v] {
				web, grafted[v] = v, true
				v.accessParent = el.obj
			}
			if !slices.Equal(el.children, children[i]) || el.webView != web {
				el.children, el.webView = children[i], web
				kids := childObjs[i]
				if web != nil {
					kids = append([]id{web.web}, kids...)
				}
				send(el.obj, "setAccessibilityChildren:", uintptr(nsArray(kids...)))
				changed = true
			}
		}
		if s.w.closed || s.accessDead {
			return
		}
		for _, v := range s.w.webViews {
			if !grafted[v] {
				v.accessParent = 0
			}
		}
		// Tab groups: AXTabs (all tabs belonging to the group) and AXValue
		// (the selected tab element), plus scroll areas' visible children.
		for _, n := range tree.Nodes {
			el := s.elements[n.ID]
			if n.Role == platform.RoleScroll && respondsTo(el.obj, "setAccessibilityVisibleChildren:") {
				send(el.obj, "setAccessibilityVisibleChildren:", uintptr(nsArray(el.visibleChildObjs()...)))
			}
			if n.Role != platform.RoleTabList {
				if el.tabs != nil || el.activeTab != 0 {
					el.tabs, el.activeTab = nil, 0
					send(el.obj, "setAccessibilityTabs:", 0)
				}
				continue
			}
			var tabIDs []uint64
			var activeTab uint64
			s.collectTabs(el.children, &tabIDs, &activeTab)
			if fresh[n.ID] || !slices.Equal(el.tabs, tabIDs) {
				el.tabs = tabIDs
				send(el.obj, "setAccessibilityTabs:", uintptr(nsArray(s.elementObjs(tabIDs)...)))
			}
			if fresh[n.ID] || el.activeTab != activeTab {
				el.activeTab = activeTab
				var activeObj id
				if activeTab != 0 {
					if tab := s.elements[activeTab]; tab != nil {
						activeObj = tab.obj
					}
				}
				send(el.obj, "setAccessibilityValue:", uintptr(activeObj))
				if !fresh[n.ID] {
					valueChanged = append(valueChanged, el.obj)
				}
			}
		}
		// Lists, tables and grids: their rows, those that show, those
		// chosen, and how many they have, built or not. A list's own rows
		// say where they are among all, as do those of a grid the app
		// says (aria-rowindex); the rows of other tables, where among
		// those.
		var selectionChanged, cellsChanged []*accessElement
		var chosenNews []string
		for i, n := range tree.Nodes {
			if n.Role != platform.RoleList && n.Role != platform.RoleTree && !n.Role.Tabular() {
				continue
			}
			el := s.elements[n.ID]
			scrollBounds := scrollClipBounds(tree.Nodes, i)
			// The column headers, in the first row that has them, which
			// VoiceOver reads with the cells of their columns.
			var headers []uint64
			for _, rid := range children[i] {
				for _, cid := range s.elements[rid].children {
					if s.elements[cid].node.Role == platform.RoleColumnHeader {
						headers = append(headers, cid)
					}
				}
				if headers != nil {
					break
				}
			}
			el.headers = headers
			var rows, shown, chosen []id
			var shownIDs, chosenIDs []uint64
			itemsSet := 0
			for _, cid := range children[i] {
				c := s.elements[cid]
				if !rowRole(c.node.Role) || n.SetSize > 0 && c.node.PosInSet == 0 && c.node.RowIndex == 0 {
					if c.node.Role == platform.RoleRow {
						s.placeCells(c, 0, nil)
					}
					continue // a table's header
				}
				index := c.node.PosInSet - 1
				switch {
				case c.node.PosInSet > 0:
				case c.node.RowIndex > 0:
					index = c.node.RowIndex - 1 // set with the row (aria-rowindex)
				default:
					index = len(rows)
					send(c.obj, "setAccessibilityIndex:", uintptr(index))
				}
				rows = append(rows, c.obj)
				if n.Role == platform.RoleList {
					// The set the items of a list of the app's own say
					// they are in (aria-setsize).
					itemsSet = max(itemsSet, c.node.SetSize)
				}
				visible := c.node.States&platform.AccessOffscreen == 0
				if visible && c.node.Bounds.W > 0 && c.node.Bounds.H > 0 {
					for _, sb := range scrollBounds {
						if !rectsIntersect(c.node.Bounds, sb) {
							visible = false
							break
						}
					}
				}
				if visible {
					shown = append(shown, c.obj)
					shownIDs = append(shownIDs, cid)
				}
				// A row holding a chosen cell is chosen, as NSTableView
				// tells the cells chosen by their rows: VoiceOver reads a
				// table's choice by them.
				byCells := c.node.Role == platform.RoleRow && s.placeCells(c, index+1, headers) && !chooses(c.node)
				if byCells != c.cellRow {
					c.cellRow = byCells
					send(c.obj, "setAccessibilitySelected:", boolArg(byCells || chooses(c.node) && c.node.States&platform.AccessChecked != 0))
				}
				if chooses(c.node) && c.node.States&platform.AccessChecked != 0 || byCells {
					chosen = append(chosen, c.obj)
					chosenIDs = append(chosenIDs, cid)
				}
			}
			el.visibleRows = shownIDs
			count := n.SetSize
			if count == 0 {
				count = n.RowCount
			}
			if count == 0 {
				count = max(itemsSet, len(rows))
			}
			if count != el.count {
				el.count = count
				send(el.obj, "setAccessibilityRowCount:", uintptr(count))
			}
			send(el.obj, "setAccessibilityRows:", uintptr(nsArray(rows...)))
			send(el.obj, "setAccessibilityVisibleRows:", uintptr(nsArray(shown...)))
			send(el.obj, "setAccessibilitySelectedRows:", uintptr(nsArray(chosen...)))
			if !slices.Equal(el.chosen, chosenIDs) {
				el.chosen = chosenIDs
				if !fresh[n.ID] { // a new list's choice did not change
					selectionChanged = append(selectionChanged, el)
				}
			}
			// The cells chosen, as a grid's selected gridcells, in its rows.
			var cells []id
			var cellIDs []uint64
			for _, rid := range children[i] {
				for _, cid := range s.elements[rid].children {
					if c := s.elements[cid]; cell(c.node.Role) && chooses(c.node) && c.node.States&platform.AccessChecked != 0 {
						cells, cellIDs = append(cells, c.obj), append(cellIDs, cid)
					}
				}
			}
			if !slices.Equal(el.chosenCells, cellIDs) {
				if !fresh[n.ID] {
					cellsChanged = append(cellsChanged, el)
					// The cells whose choice changed tell it too, as
					// WebKit's gridcells do; VoiceOver reads it of
					// neither, so a cell chosen, not new, where the focus
					// is not is read out, as the focus would read it.
					for _, cid := range cellIDs {
						if !slices.Contains(el.chosenCells, cid) {
							cellsChanged = append(cellsChanged, s.elements[cid])
							if cid != tree.Focus && !fresh[cid] && tree.Selected != "" {
								chosenNews = append(chosenNews, s.elements[cid].node.Label)
							}
						}
					}
					for _, cid := range el.chosenCells {
						if c := s.elements[cid]; c != nil && !slices.Contains(cellIDs, cid) {
							cellsChanged = append(cellsChanged, c)
						}
					}
				}
				el.chosenCells = cellIDs
				send(el.obj, "setAccessibilitySelectedCells:", uintptr(nsArray(cells...)))
			}
		}
		if s.w.closed || s.accessDead {
			return
		}
		release(s.topLevel)
		s.topLevel = retain(nsArray(top...))
		live := make(map[uint64]bool, len(tree.Nodes))
		for _, n := range tree.Nodes {
			live[n.ID] = true
		}
		for nid, el := range s.elements {
			if !live[nid] {
				postNote(el.obj, "AXUIElementDestroyed")
				delete(s.w.b.byAccess, el.obj)
				release(el.obj)
				delete(s.elements, nid)
				changed = true
			}
		}
		if s.w.closed || s.accessDead {
			return
		}
		// What the elements control (aria-controls), among those left.
		for _, n := range tree.Nodes {
			el := s.elements[n.ID]
			if el == nil || len(n.Controls) == 0 && el.linked == nil {
				continue
			}
			var linked []id
			for _, cid := range n.Controls {
				if c := s.elements[cid]; c != nil {
					linked = append(linked, c.obj)
				}
			}
			if !slices.Equal(el.linked, linked) {
				el.linked = linked
				send(el.obj, "setAccessibilityLinkedUIElements:", uintptr(nsArray(linked...)))
			}
		}
		if s.w.closed || s.accessDead {
			return
		}
		oldFocus := s.access.Focus
		announcements, alerts := tree.Announcements, tree.Alerts
		s.access = *tree
		s.access.Announcements, s.access.Alerts = nil, nil
		if changed {
			postNote(s.view, "AXLayoutChanged")
		}
		for _, obj := range valueChanged {
			postNote(obj, "AXValueChanged")
		}
		for _, obj := range titleChanged {
			postNote(obj, "AXTitleChanged")
		}
		for _, obj := range expandedChanged {
			postNote(obj, "AXExpandedChanged")
		}
		for _, obj := range rowExpanded {
			postNote(obj, "AXRowExpanded")
		}
		for _, obj := range rowCollapsed {
			postNote(obj, "AXRowCollapsed")
		}
		for _, m := range selMoved {
			postSelectionChange(m.obj, m.c)
		}
		for _, el := range selectionChanged {
			postNote(el.obj, "AXSelectedRowsChanged")
		}
		for _, el := range cellsChanged {
			postNote(el.obj, "AXSelectedCellsChanged")
		}
		for _, obj := range busyChanged {
			postNote(obj, "AXElementBusyChanged")
		}
		if tree.Focus != oldFocus {
			if tree.Focus == 0 {
				postNote(s.view, "AXFocusedUIElementChanged")
			} else if el := s.elements[tree.Focus]; el != nil {
				postNote(el.obj, "AXFocusedUIElementChanged")
			}
		}
		for _, text := range slices.Concat(chosenNews, announcements) {
			announce(s.w.b.app, text, false)
		}
		for _, text := range alerts {
			announce(s.w.b.app, text, true)
		}
	})
}

// destroyAccess retires a surface before notifying AppKit. A notification may
// reenter this method or UpdateAccessibility, so detach ownership first and
// defer releasing elements that an active update can still be using.
func (s *surface) destroyAccess() {
	s.accessDead = true
	s.accessPending = nil
	if s.updating {
		return
	}
	elements, top := s.elements, s.topLevel
	s.elements, s.topLevel, s.access = nil, 0, platform.AccessTree{}
	for _, v := range s.w.webViews {
		v.accessParent = 0
	}
	for _, el := range elements {
		delete(s.w.b.byAccess, el.obj)
		postNote(el.obj, "AXUIElementDestroyed")
		release(el.obj)
	}
	release(top)
}

// accessAt returns the frontmost visible, non-pass-through element at a
// point of the view.
func (s *surface) accessAt(x, y float64) id {
	nodes := s.access.Nodes
	for i := len(nodes) - 1; i >= 0; i-- {
		n := &nodes[i]
		if n.States&(platform.AccessOffscreen|platform.AccessPassThrough) != 0 {
			continue
		}
		b := n.Bounds
		if b.W <= 0 || b.H <= 0 || x < b.X || y < b.Y || x >= b.X+b.W || y >= b.Y+b.H {
			continue
		}
		clipped := false
		for p := n.Parent; p >= 0 && p < len(nodes); p = nodes[p].Parent {
			pn := &nodes[p]
			if pn.States&platform.AccessOffscreen != 0 {
				clipped = true
				break
			}
			if pn.Role == platform.RoleScroll {
				pb := pn.Bounds
				if x < pb.X || y < pb.Y || x >= pb.X+pb.W || y >= pb.Y+pb.H {
					clipped = true
					break
				}
			}
		}
		if clipped {
			continue
		}
		if el := s.elements[n.ID]; el != nil {
			return el.obj
		}
	}
	return 0
}

// screenRect converts a rectangle of the view to the screen.
func (s *surface) screenRect(b platform.RectF) NSRect {
	inWindow := msgConvertRectView(s.view, sel("convertRect:toView:"), NSRect{Origin: NSPoint{b.X, b.Y}, Size: NSSize{b.W, b.H}}, 0)
	return msgRectToRect(s.w.win, sel("convertRectToScreen:"), inWindow)
}

func (b *Backend) accessElementOf(obj id) *accessElement {
	el := b.byAccess[obj]
	if el == nil || el.s.w.closed {
		return nil
	}
	// AppKit asks the element for what it does not hold itself, for a
	// client that kept the element and never asks the view again: a
	// query as the view's are, but for those the setters of an update
	// cause. The tree it has told anew may hold the element no more.
	if s := el.s; !s.updating && !s.accessDead {
		s.accessRequested()
		if b.byAccess[obj] != el || s.w.closed {
			return nil
		}
	}
	return el
}

// act sends an action of assistive technology to the content.
func (el *accessElement) act(a platform.AccessActionKind, text string) bool {
	if el.s.updating {
		return false
	}
	el.s.send(platform.SurfaceEvent{Kind: platform.AccessAction, ID: el.node.ID, Action: a, Text: text})
	return true
}

// legacyActions are the actions of nodes by their names in AppKit's older
// API: AXScrollToVisible is NSAccessibilityScrollToVisibleAction, which
// AppKit exports only since macOS 26.
var legacyActions = []struct {
	name   string
	action platform.AccessActions
	kind   platform.AccessActionKind
}{
	{"AXPress", platform.ActionPress, platform.AccessPress},
	{"AXIncrement", platform.ActionIncrement, platform.AccessIncrement},
	{"AXDecrement", platform.ActionDecrement, platform.AccessDecrement},
	{"AXScrollToVisible", platform.ActionScrollIntoView, platform.AccessScrollIntoView},
}

func registerAccessClass() {
	b := func() *Backend { return theBackend }
	allowed := map[objc.SEL]platform.AccessActions{
		sel("accessibilityPerformPress"):     platform.ActionPress,
		sel("accessibilityPerformIncrement"): platform.ActionIncrement,
		sel("accessibilityPerformDecrement"): platform.ActionDecrement,
		sel("setAccessibilityValue:"):        platform.ActionSetValue,
		sel("setAccessibilitySelectedText:"): platform.ActionSetValue,
		sel("setAccessibilityFocused:"):      platform.ActionFocus,
		sel("setAccessibilityDisclosed:"):    platform.ActionExpand,
	}
	setValueSel := sel("setAccessibilityValue:")
	setSelTextSel := sel("setAccessibilitySelectedText:")
	showMenuSel := sel("accessibilityPerformShowMenu")
	placeholderSel := sel("accessibilityPlaceholderValue")
	textOnlySels := map[objc.SEL]bool{
		sel("accessibilityInsertionPointLineNumber"):  true,
		sel("accessibilityVisibleCharacterRange"):     true,
		sel("accessibilityNumberOfCharacters"):        true,
		sel("accessibilitySelectedText"):              true,
		sel("accessibilitySelectedTextRange"):         true,
		sel("accessibilityStringForRange:"):           true,
		sel("accessibilityAttributedStringForRange:"): true,
		sel("accessibilityLineForIndex:"):             true,
		sel("accessibilityRangeForLine:"):             true,
		sel("accessibilityFrameForRange:"):            true,
		sel("setAccessibilitySelectedTextRange:"):     true,
	}
	classDef("MyGoAccessibilityElement", "NSAccessibilityElement", nil, []objc.MethodDef{
		method("accessibilityFrame", func(self id, _ objc.SEL) NSRect {
			if el := b().accessElementOf(self); el != nil {
				return el.s.screenRect(el.node.Bounds)
			}
			return NSRect{}
		}),
		// What the app calls the element's role, as WebKit says
		// aria-roledescription, else AppKit's name of it.
		method("accessibilityRoleDescription", func(self id, cmd objc.SEL) id {
			if el := b().accessElementOf(self); el != nil && roleDescription(el.node) != "" {
				return nsString(roleDescription(el.node))
			}
			return sendSuper(self, "MyGoAccessibilityElement", cmd)
		}),
		method("isAccessibilityFocused", func(self id, _ objc.SEL) bool {
			el := b().accessElementOf(self)
			return el != nil && el.s.access.Focus == el.node.ID
		}),
		// AXInvalid, which the newer API lacks, says a value is not valid,
		// as WebKit's fields do, AXMenuItemMarkChar what an item of a
		// menu shows of its choice, AXElementBusy that the content is
		// about to change, AXARIACurrent which item of those around it the
		// element is the current one of, and AXAutocompleteValue what a
		// text field's suggestions complete, as WebKit's say aria-busy,
		// aria-current and aria-autocomplete.
		method("accessibilityAttributeNames", func(self id, cmd objc.SEL) id {
			names := sendSuper(self, "MyGoAccessibilityElement", cmd)
			el := b().accessElementOf(self)
			if el == nil {
				return names
			}
			if el.node.States&platform.AccessInvalid != 0 {
				names = send(names, "arrayByAddingObject:", uintptr(nsString("AXInvalid")))
			}
			// The elements holding its error, as WebKit's say
			// aria-errormessage.
			if errorMessages(el.node) {
				names = send(names, "arrayByAddingObject:", uintptr(nsString("AXErrorMessageElements")))
			}
			if menuItem(el.node.Role) {
				names = send(names, "arrayByAddingObject:", uintptr(nsString("AXMenuItemMarkChar")))
			}
			// The kind of popup the element opens, as WebKit's say
			// aria-haspopup.
			if el.node.HasPopup != platform.PopupNone {
				names = send(names, "arrayByAddingObject:", uintptr(nsString("AXPopupValue")))
			}
			names = send(names, "arrayByAddingObject:", uintptr(nsString("AXElementBusy")))
			// Whether it can be used: the older API does not list or answer
			// AXEnabled for what setAccessibilityEnabled: set, and VoiceOver
			// would read every disabled control as available.
			names = send(names, "arrayByAddingObject:", uintptr(nsString("AXEnabled")))
			// Where a cell is and whether it is chosen, and the cells a
			// table has chosen, which AppKit's names of an AXCell and an
			// AXTable leave out though their setters are called.
			var more []string
			switch r := el.node.Role; {
			case cell(r):
				more = []string{"AXRowIndexRange", "AXColumnIndexRange"}
				if chooses(el.node) {
					more = append(more, "AXSelected")
				}
				if el.header != 0 {
					more = append(more, "AXColumnHeaderUIElements")
				}
				if r != platform.RoleCell {
					more = append(more, "AXSortDirection") // as WebKit's headers
				}
			case r.Tabular() || r == platform.RoleList || r == platform.RoleTree:
				more = []string{"AXVisibleRows", "AXSelectedRows"}
				if r.Tabular() {
					more = append(more, "AXSelectedCells")
					if el.headers != nil {
						more = append(more, "AXColumnHeaderUIElements")
					}
				}
			case r == platform.RoleScroll:
				more = []string{"AXVisibleChildren"}
			case r == platform.RoleTabList:
				more = []string{"AXTabs", "AXValue"}
			}
			if orientation(el.node) != 0 {
				more = append(more, "AXOrientation")
			}
			if rangedValue(el.node) {
				more = append(more, "AXMinValue", "AXMaxValue", "AXValue")
			}
			if roleDescription(el.node) != "" {
				more = append(more, "AXRoleDescription")
			}
			// What describes it (Description, DescribedBy, ErrorMessage),
			// which the older API neither lists nor answers for what
			// setAccessibilityHelp: set, as it does AXEnabled.
			if el.node.Description != "" {
				more = append(more, "AXHelp")
			}
			// Whether it is expanded: AppKit omits AXExpanded in the older
			// API when setAccessibilityExpanded: is called with false on
			// roles such as AXButton.
			if expands(el.node) {
				more = append(more, "AXExpanded")
			}
			for _, name := range more {
				if a := nsString(name); !sendBool(names, "containsObject:", uintptr(a)) {
					names = send(names, "arrayByAddingObject:", uintptr(a))
				}
			}
			if el.node.Current != platform.CurrentNone {
				names = send(names, "arrayByAddingObject:", uintptr(nsString("AXARIACurrent")))
			}
			if el.node.AutoComplete != platform.AutoCompleteNone {
				names = send(names, "arrayByAddingObject:", uintptr(nsString("AXAutocompleteValue")))
			}
			// How a live region is read, as WebKit's say aria-live,
			// aria-atomic and aria-relevant.
			if live, _ := el.node.Role.Live(); live != "" {
				for _, name := range []string{"AXARIALive", "AXARIAAtomic", "AXARIARelevant"} {
					names = send(names, "arrayByAddingObject:", uintptr(nsString(name)))
				}
			}
			if valueText(el.node) {
				names = send(names, "arrayByAddingObject:", uintptr(nsString("AXValueDescription")))
			}
			// The keys that press or focus it, as WebKit's elements say
			// aria-keyshortcuts.
			if el.node.KeyShortcuts != "" {
				names = send(names, "arrayByAddingObject:", uintptr(nsString("AXKeyShortcutsValue")))
			}
			// The size of a grid, and the place of its rows and cells, as
			// WebKit's say aria-rowcount and the like.
			for _, attr := range ariaGridAttrs {
				if el.ariaGrid(attr) > 0 {
					names = send(names, "arrayByAddingObject:", uintptr(nsString(attr)))
				}
			}
			return names
		}),
		method("accessibilityAttributeValue:", func(self id, cmd objc.SEL, attr id) id {
			if el := b().accessElementOf(self); el != nil {
				switch stringOf(attr) {
				case "AXInvalid":
					if el.node.States&platform.AccessInvalid != 0 {
						return nsString("true")
					}
				case "AXErrorMessageElements":
					if errorMessages(el.node) {
						objs := make([]id, 0, len(el.node.ErrorMessage))
						for _, mid := range el.node.ErrorMessage {
							if m := el.s.elements[mid]; m != nil {
								objs = append(objs, m.obj)
							}
						}
						return nsArray(objs...)
					}
				case "AXMenuItemMarkChar":
					if m := markChar(el.node); m != "" {
						return nsString(m)
					}
					if menuItem(el.node.Role) {
						return 0
					}
				case "AXPopupValue":
					if p := el.node.HasPopup; p != platform.PopupNone {
						return nsString(p.String())
					}
				case "AXElementBusy":
					return nsBool(el.node.States&platform.AccessBusy != 0)
				case "AXEnabled":
					return nsBool(el.node.States&platform.AccessDisabled == 0)
				case "AXExpanded":
					if expands(el.node) {
						return nsBool(el.node.States&platform.AccessExpanded != 0)
					}
				// What describes it, as the newer API's accessibilityHelp:
				// its error first while invalid, then its description, a
				// line each.
				case "AXHelp":
					if el.node.Description != "" {
						return nsString(el.node.Description)
					}
					return 0
				// The role and subrole the newer API was given, so that
				// both APIs agree: AppKit's answer here missed a header
				// made a sort button, and a grid's table.
				case "AXRole", "AXSubrole":
					role, subrole := roleOf(el.node)
					if stringOf(attr) == "AXRole" {
						return nsString(role)
					}
					if subrole != "" {
						return nsString(subrole)
					}
					return 0
				// The role description the app gives, which AppKit's
				// answer here leaves out though accessibilityRoleDescription
				// gives it.
				case "AXRoleDescription":
					if roleDescription(el.node) != "" {
						return nsString(roleDescription(el.node))
					}
				case "AXSelected":
					if cell(el.node.Role) && chooses(el.node) {
						return nsBool(el.node.States&platform.AccessChecked != 0)
					}
					if el.cellRow {
						return nsBool(true)
					}
				case "AXRowIndexRange", "AXColumnIndexRange":
					i, n := el.at[0], el.at[2]
					if stringOf(attr) == "AXColumnIndexRange" {
						i, n = el.at[1], el.at[3]
					}
					if cell(el.node.Role) && i > 0 {
						return send(class("NSValue"), "valueWithRange:", uintptr(i-1), uintptr(n))
					}
				case "AXSelectedCells", "AXSelectedRows", "AXColumnHeaderUIElements", "AXVisibleRows":
					r := el.node.Role
					var ids []uint64
					switch {
					case (r.Tabular() || r == platform.RoleList || r == platform.RoleTree) && stringOf(attr) == "AXVisibleRows":
						ids = el.visibleRows
					case r.Tabular() && stringOf(attr) == "AXSelectedCells":
						ids = el.chosenCells
					case (r.Tabular() || r == platform.RoleList || r == platform.RoleTree) && stringOf(attr) == "AXSelectedRows":
						ids = el.chosen
					case r.Tabular():
						ids = el.headers
					case cell(r) && el.header != 0:
						ids = []uint64{el.header}
					default:
						return sendSuper(self, "MyGoAccessibilityElement", cmd, uintptr(attr))
					}
					return nsArray(el.s.elementObjs(ids)...)
				case "AXVisibleChildren":
					if el.node.Role == platform.RoleScroll {
						return nsArray(el.visibleChildObjs()...)
					}
				case "AXTabs":
					if el.node.Role == platform.RoleTabList {
						return nsArray(el.s.elementObjs(el.tabs)...)
					}
				case "AXOrientation":
					switch orientation(el.node) {
					case 1:
						return nsString("AXVerticalOrientation")
					case 2:
						return nsString("AXHorizontalOrientation")
					}
				case "AXMinValue":
					if rangedValue(el.node) {
						return msgFloatID(class("NSNumber"), sel("numberWithDouble:"), el.node.Min)
					}
				case "AXMaxValue":
					if rangedValue(el.node) {
						return msgFloatID(class("NSNumber"), sel("numberWithDouble:"), el.node.Max)
					}
				case "AXValue":
					if el.node.Role == platform.RoleTabList {
						if el.activeTab != 0 {
							if t := el.s.elements[el.activeTab]; t != nil {
								return t.obj
							}
						}
						return 0
					}
					if rangedValue(el.node) {
						return valueOf(el.node)
					}
				case "AXSortDirection":
					if r := el.node.Role; r == platform.RoleColumnHeader || r == platform.RoleRowHeader {
						switch {
						case el.node.States&platform.AccessSortAscending != 0:
							return nsString("AXAscendingSortDirection")
						case el.node.States&platform.AccessSortDescending != 0:
							return nsString("AXDescendingSortDirection")
						}
						return nsString("AXUnknownSortDirection")
					}
				case "AXARIACurrent":
					if c := el.node.Current; c != platform.CurrentNone {
						return nsString(c.String())
					}
				case "AXAutocompleteValue":
					if a := el.node.AutoComplete; a != platform.AutoCompleteNone {
						return nsString(a.String())
					}
				case "AXARIALive", "AXARIAAtomic", "AXARIARelevant":
					if live, atomic := el.node.Role.Live(); live != "" {
						switch stringOf(attr) {
						case "AXARIALive":
							return nsString(live)
						case "AXARIAAtomic":
							return nsBool(atomic)
						}
						return nsString("additions text") // ARIA's default
					}
				case "AXValueDescription":
					if valueText(el.node) {
						return nsString(el.node.Value)
					}
				case "AXKeyShortcutsValue":
					if el.node.KeyShortcuts != "" {
						return nsString(el.node.KeyShortcuts)
					}
				case "AXARIARowCount", "AXARIAColumnCount", "AXARIARowIndex", "AXARIAColumnIndex":
					if v := el.ariaGrid(stringOf(attr)); v > 0 {
						return nsNumberInt(v)
					}
				}
			}
			return sendSuper(self, "MyGoAccessibilityElement", cmd, uintptr(attr))
		}),
		// The older API asks which attributes are settable, which
		// NSAccessibilityElement does not answer (calling super throws):
		// AppKit's answer without it is the attributes of the setters the
		// class overrides, AXValue, AXFocused and a row's AXDisclosing,
		// kept but for the value of a read-only element, which is not
		// settable, as WebKit's.
		method("accessibilityIsAttributeSettable:", func(self id, _ objc.SEL, attr id) bool {
			el := b().accessElementOf(self)
			if el == nil {
				return false
			}
			switch stringOf(attr) {
			case "AXValue":
				// Nor is the value of anything read-only (aria-readonly),
				// as Core-AAM maps it.
				if el.node.States&platform.AccessReadOnly != 0 {
					return false
				}
				return (textual(el.node.Role) || el.node.Role == platform.RoleSplitter) && el.node.Actions&platform.ActionSetValue != 0
			case "AXSelectedText":
				return textual(el.node.Role) && el.node.Actions&platform.ActionSetValue != 0
			case "AXFocused":
				return el.node.Actions&platform.ActionFocus != 0
			case "AXDisclosing":
				return el.node.Role == platform.RoleTreeItem && el.node.Actions&platform.ActionExpand != 0
			}
			return false
		}),
		method("isAccessibilitySelectorAllowed:", func(self id, cmd objc.SEL, selector objc.SEL) bool {
			if el := b().accessElementOf(self); el != nil {
				if selector == showMenuSel {
					return showsMenu(el.node)
				}
				if action, ok := allowed[selector]; ok {
					if selector == setValueSel || selector == setSelTextSel {
						if selector == setValueSel && el.node.Role == platform.RoleSplitter {
							return el.node.Actions&action != 0
						}
						return textual(el.node.Role) && el.node.Actions&action != 0
					}
					return el.node.Actions&action != 0
				}
				if selector == placeholderSel {
					return textual(el.node.Role) && el.node.Placeholder != ""
				}
				if textOnlySels[selector] {
					return textual(el.node.Role)
				}
			}
			return byte(sendSuper(self, "MyGoAccessibilityElement", cmd, uintptr(selector))) != 0
		}),
		// Scrolling into view is an action of the older API alone, which
		// VoiceOver asks for as it moves to what is out of view: answering
		// it, an element answers for all its actions there.
		method("accessibilityActionNames", func(self id, _ objc.SEL) id {
			var names []id
			if el := b().accessElementOf(self); el != nil {
				for _, a := range legacyActions {
					if el.node.Actions&a.action != 0 {
						names = append(names, nsString(a.name))
					}
				}
				if showsMenu(el.node) {
					names = append(names, nsString("AXShowMenu"))
				}
			}
			return nsArray(names...)
		}),
		method("accessibilityActionDescription:", func(self id, _ objc.SEL, action id) id {
			r, _, _ := purego.SyscallN(actionDescription, uintptr(action))
			return id(r)
		}),
		method("accessibilityPerformAction:", func(self id, _ objc.SEL, action id) {
			el := b().accessElementOf(self)
			if el == nil {
				return
			}
			name := stringOf(action)
			for _, a := range legacyActions {
				if a.name == name && el.node.Actions&a.action != 0 {
					el.act(a.kind, "")
				}
			}
			if name == "AXShowMenu" && showsMenu(el.node) {
				el.act(platform.AccessPress, "")
			}
		}),
		method("accessibilityPerformPress", func(self id, _ objc.SEL) bool {
			el := b().accessElementOf(self)
			return el != nil && el.act(platform.AccessPress, "")
		}),
		// Opening the popup of an element having one (aria-haspopup),
		// which pressing it does.
		method("accessibilityPerformShowMenu", func(self id, _ objc.SEL) bool {
			el := b().accessElementOf(self)
			return el != nil && showsMenu(el.node) && el.act(platform.AccessPress, "")
		}),
		method("accessibilityPerformIncrement", func(self id, _ objc.SEL) bool {
			el := b().accessElementOf(self)
			return el != nil && el.act(platform.AccessIncrement, "")
		}),
		method("accessibilityPerformDecrement", func(self id, _ objc.SEL) bool {
			el := b().accessElementOf(self)
			return el != nil && el.act(platform.AccessDecrement, "")
		}),
		// Opening and closing a row of an outline, as VoiceOver does.
		method("setAccessibilityDisclosed:", func(self id, cmd objc.SEL, open bool) {
			sendSuper(self, "MyGoAccessibilityElement", cmd, boolArg(open))
			if el := b().accessElementOf(self); el != nil && el.node.Actions&platform.ActionExpand != 0 {
				kind := platform.AccessCollapse
				if open {
					kind = platform.AccessExpand
				}
				el.act(kind, "")
			}
		}),
		method("setAccessibilityFocused:", func(self id, _ objc.SEL, focused bool) {
			if el := b().accessElementOf(self); el != nil && focused {
				el.act(platform.AccessFocus, "")
			}
		}),
		method("setAccessibilityValue:", func(self id, cmd objc.SEL, value id) {
			// What assistive technology writes to a password field is
			// not kept, or any other could read it back; the content's
			// own value, empty, still is.
			el := b().accessElementOf(self)
			if el == nil || !secret(el.node) || el.s.updating {
				sendSuper(self, "MyGoAccessibilityElement", cmd, uintptr(value))
			}
			if el != nil && (textual(el.node.Role) || el.node.Role == platform.RoleSplitter && el.node.Actions&platform.ActionSetValue != 0) {
				el.act(platform.AccessSetValue, stringOf(value))
			}
		}),
		// Typing into a text field over its selection, as Voice Control,
		// dictation and automation insert text (kAXSelectedTextAttribute).
		method("setAccessibilitySelectedText:", func(self id, cmd objc.SEL, text id) {
			el := b().accessElementOf(self)
			if el == nil || !secret(el.node) {
				sendSuper(self, "MyGoAccessibilityElement", cmd, uintptr(text))
			}
			if el != nil && textual(el.node.Role) && el.node.Actions&platform.ActionSetValue != 0 {
				el.act(platform.AccessInsertText, stringOf(text))
			}
		}),
		// Moving the selection of a text field, as VoiceOver does.
		method("setAccessibilitySelectedTextRange:", func(self id, cmd objc.SEL, r nsRange) {
			sendSuper(self, "MyGoAccessibilityElement", cmd, uintptr(r.Location), uintptr(r.Length))
			el := b().accessElementOf(self)
			if el == nil || !textual(el.node.Role) || el.s.updating {
				return
			}
			u := utf16.Encode([]rune(el.node.Value))
			lo := int(min(r.Location, uint(len(u))))
			hi := int(min(uint(lo)+r.Length, uint(len(u))))
			start := len(utf16.Decode(u[:lo]))
			end := start + len(utf16.Decode(u[lo:hi]))
			el.s.send(platform.SurfaceEvent{Kind: platform.AccessAction, ID: el.node.ID, Action: platform.AccessSelectText, From: start, To: end})
		}),
		// The text of text fields, for reading by characters and lines.
		method("accessibilityStringForRange:", func(self id, _ objc.SEL, r nsRange) id {
			el := b().accessElementOf(self)
			if el == nil {
				return 0
			}
			u := utf16.Encode([]rune(el.node.Value))
			lo := int(min(r.Location, uint(len(u))))
			hi := int(min(uint(lo)+r.Length, uint(len(u))))
			return nsString(string(utf16.Decode(u[lo:hi])))
		}),
		// The formats of a rich text's runs, as NSTextView gives them, in
		// accessibility's own keys: VoiceOver reads them as bold, italic,
		// links.
		method("accessibilityAttributedStringForRange:", func(self id, _ objc.SEL, r nsRange) id {
			el := b().accessElementOf(self)
			if el == nil {
				return 0
			}
			return attributedAccessString(&el.node, r)
		}),
		// Lines of the text, which VoiceOver reads by: a line ends after
		// its line feed, as the Windows and Linux bridges take lines.
		method("accessibilityLineForIndex:", func(self id, _ objc.SEL, i int) int {
			if el := b().accessElementOf(self); el != nil {
				return platform.LineOfUnit(el.node.Value, i)
			}
			return 0
		}),
		method("accessibilityRangeForLine:", func(self id, _ objc.SEL, line int) nsRange {
			if el := b().accessElementOf(self); el != nil {
				if start, n, ok := platform.LineUnits(el.node.Value, line); ok {
					return nsRange{Location: uint(start), Length: uint(n)}
				}
			}
			return nsRange{Location: nsNotFound}
		}),
		// The line the caret is on, which VoiceOver reads as it moves,
		// and the text in view, found as asked rather than every frame,
		// as they take a walk through the text.
		method("accessibilityInsertionPointLineNumber", func(self id, _ objc.SEL) int {
			el := b().accessElementOf(self)
			if el == nil {
				return 0
			}
			line, i := 0, 0
			for _, r := range el.node.Value {
				if i >= el.node.SelStart {
					break
				}
				if r == '\n' {
					line++
				}
				i++
			}
			return line
		}),
		method("accessibilityVisibleCharacterRange", func(self id, _ objc.SEL) nsRange {
			el := b().accessElementOf(self)
			if el == nil {
				return nsRange{}
			}
			n := &el.node
			if len(n.LineBoxes) == 0 {
				return nsRange{Length: uint(units([]rune(n.Value)))}
			}
			first, _, _ := platform.LineUnits(n.Value, n.LineBoxes[0].Line)
			start, count, _ := platform.LineUnits(n.Value, n.LineBoxes[len(n.LineBoxes)-1].Line)
			return nsRange{Location: uint(first), Length: uint(max(start+count-first, 0))}
		}),
		// Where a range shows, which VoiceOver's cursor outlines: the
		// lines it is on, as the content laid them out, else the element.
		method("accessibilityFrameForRange:", func(self id, _ objc.SEL, r nsRange) NSRect {
			if el := b().accessElementOf(self); el != nil {
				lo := int(min(r.Location, uint(1<<31)))
				n := int(min(r.Length, uint(1<<31)))
				return el.s.screenRect(platform.RangeBounds(&el.node, lo, n))
			}
			return NSRect{}
		}),
	})
}

// accessViewMethods are the methods of the surface view that make it the
// container of the elements.
func accessViewMethods() []objc.MethodDef {
	b := func() *Backend { return theBackend }
	return []objc.MethodDef{
		method("isAccessibilityElement", func(self id, _ objc.SEL) bool { return false }),
		method("accessibilityChildren", func(self id, _ objc.SEL) id {
			s := b().surfaceOf(self)
			if s == nil {
				return 0
			}
			s.accessRequested()
			if s.topLevel == 0 {
				return nsArray()
			}
			return s.topLevel
		}),
		method("accessibilityHitTest:", func(self id, _ objc.SEL, p NSPoint) id {
			s := b().surfaceOf(self)
			if s == nil {
				return self
			}
			loadAccess()
			s.accessRequested()
			inWindow := msgPointToPoint(s.w.win, sel("convertPointFromScreen:"), p)
			v := msgPointFromView(self, sel("convertPoint:fromView:"), inWindow, 0)
			if obj := s.accessAt(v.X, v.Y); obj != 0 {
				return obj
			}
			return self
		}),
		method("accessibilityFocusedUIElement", func(self id, _ objc.SEL) id {
			s := b().surfaceOf(self)
			if s == nil {
				return self
			}
			s.accessRequested()
			if el := s.elements[s.access.Focus]; el != nil {
				return el.obj
			}
			return self
		}),
	}
}
