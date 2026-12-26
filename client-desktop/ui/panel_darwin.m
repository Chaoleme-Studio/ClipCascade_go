//go:build darwin

#import <AppKit/AppKit.h>

extern void ccHistoryConnect(void);
extern void ccHistoryDisconnect(void);
extern void ccHistoryQuit(void);
extern void ccHistoryCopy(char *itemID);
extern void ccHistoryClear(void);

// MARK: - Helpers

static NSImage *ccSymbolImage(NSString *symbolName, CGFloat pointSize, NSFontWeight weight, NSColor *tintColor) {
    if (@available(macOS 11.0, *)) {
        NSImage *img = [NSImage imageWithSystemSymbolName:symbolName accessibilityDescription:nil];
        if (!img) return nil;
        NSImageSymbolConfiguration *cfg = [NSImageSymbolConfiguration configurationWithPointSize:pointSize weight:weight];
        if (@available(macOS 12.0, *)) {
            if (tintColor) {
                cfg = [cfg configurationByApplyingConfiguration:[NSImageSymbolConfiguration configurationWithHierarchicalColor:tintColor]];
            }
        }
        NSImage *configured = [img imageWithSymbolConfiguration:cfg] ?: img;
        return configured;
    }
    return nil;
}

static BOOL ccIsURLText(NSString *text) {
    if (!text.length || text.length > 2048) return NO;
    NSString *trimmed = [text stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];
    if ([trimmed rangeOfCharacterFromSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]].location != NSNotFound) {
        return NO;
    }
    return [trimmed hasPrefix:@"http://"] || [trimmed hasPrefix:@"https://"];
}

static BOOL ccIsCodeText(NSString *text) {
    if (!text.length) return NO;
    NSString *trimmed = [text stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];
    if (([trimmed hasPrefix:@"{"] && [trimmed hasSuffix:@"}"]) ||
        ([trimmed hasPrefix:@"["] && [trimmed hasSuffix:@"]"]) ||
        [trimmed hasPrefix:@"#!/"] ||
        [trimmed hasPrefix:@"<html"] ||
        [trimmed hasPrefix:@"<!DOCTYPE"]) {
        return YES;
    }
    NSArray<NSString *> *markers = @[
        @"func ", @"function ", @"const ", @"import ", @"export ", @"package ",
        @"SELECT ", @"CREATE TABLE", @"class ", @"struct ", @"impl ", @"def ",
        @"return ", @"curl ", @"docker ", @"git ", @"kubectl ", @"ssh "
    ];
    for (NSString *marker in markers) {
        if ([trimmed containsString:marker]) return YES;
    }
    NSUInteger newlines = [[trimmed componentsSeparatedByCharactersInSet:[NSCharacterSet newlineCharacterSet]] count];
    if (newlines >= 3 && ([trimmed containsString:@"{"] || [trimmed containsString:@";"] || [trimmed containsString:@"=>"] || [trimmed containsString:@":="])) {
        return YES;
    }
    return NO;
}

static NSString *ccCleanSingleLine(NSString *raw) {
    if (!raw.length) return @"";
    NSArray<NSString *> *parts = [raw componentsSeparatedByCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];
    NSMutableArray<NSString *> *nonEmpty = [NSMutableArray arrayWithCapacity:parts.count];
    for (NSString *p in parts) {
        if (p.length) {
            [nonEmpty addObject:p];
            if (nonEmpty.count >= 40) break;
        }
    }
    return [nonEmpty componentsJoinedByString:@" "];
}

static NSString *ccShortHost(NSString *urlString) {
    NSString *trimmed = [urlString stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];
    NSURL *url = [NSURL URLWithString:trimmed];
    return url.host ?: @"";
}

static NSImage *ccCroppedThumbnail(NSString *path, NSSize targetSize) {
    if (!path.length) return nil;
    NSImage *source = [[NSImage alloc] initWithContentsOfFile:path];
    if (!source || source.size.width <= 0 || source.size.height <= 0) return nil;
    NSSize srcSize = source.size;
    CGFloat scale = MAX(targetSize.width / srcSize.width, targetSize.height / srcSize.height);
    CGFloat drawW = srcSize.width * scale;
    CGFloat drawH = srcSize.height * scale;
    NSRect drawRect = NSMakeRect((targetSize.width - drawW) * 0.5, (targetSize.height - drawH) * 0.5, drawW, drawH);

    NSImage *thumb = [[NSImage alloc] initWithSize:targetSize];
    [thumb lockFocus];
    [[NSGraphicsContext currentContext] setImageInterpolation:NSImageInterpolationHigh];
    [source drawInRect:drawRect fromRect:NSZeroRect operation:NSCompositingOperationCopy fraction:1.0];
    [thumb unlockFocus];
    return thumb;
}

static NSString *ccImagePixelSummary(NSImage *image) {
    if (!image) return @"";
    NSInteger maxW = 0, maxH = 0;
    for (NSImageRep *rep in image.representations) {
        if (rep.pixelsWide > maxW) maxW = rep.pixelsWide;
        if (rep.pixelsHigh > maxH) maxH = rep.pixelsHigh;
    }
    if (maxW <= 0 || maxH <= 0) {
        maxW = (NSInteger)llround(image.size.width);
        maxH = (NSInteger)llround(image.size.height);
    }
    if (maxW > 0 && maxH > 0) {
        return [NSString stringWithFormat:@"%ld × %ld px", (long)maxW, (long)maxH];
    }
    return @"";
}

// MARK: - Dynamic Appearance Adaptive Surface View

@interface CCSurfaceBox : NSView
@property(nonatomic, assign) CGFloat cornerRadiusValue;
@property(nonatomic, assign) CGFloat fillAlpha;
@property(nonatomic, assign) CGFloat borderAlpha;
@property(nonatomic, strong) NSColor *customFillColor;
@property(nonatomic, strong) NSColor *customBorderColor;
@end

@implementation CCSurfaceBox
- (instancetype)initWithFrame:(NSRect)frameRect {
    self = [super initWithFrame:frameRect];
    if (self) {
        self.wantsLayer = YES;
        self.cornerRadiusValue = 11.0;
        self.fillAlpha = 0.55;
        self.borderAlpha = 0.65;
    }
    return self;
}
- (BOOL)wantsUpdateLayer { return YES; }
- (void)updateLayer {
    [self.effectiveAppearance performAsCurrentDrawingAppearance:^{
        NSColor *fill = self.customFillColor ?: [[NSColor controlBackgroundColor] colorWithAlphaComponent:self.fillAlpha];
        NSColor *border = self.customBorderColor ?: [[NSColor separatorColor] colorWithAlphaComponent:self.borderAlpha];
        self.layer.cornerRadius = self.cornerRadiusValue;
        self.layer.masksToBounds = YES;
        self.layer.backgroundColor = fill.CGColor;
        self.layer.borderWidth = self.borderAlpha > 0.0 ? 0.75 : 0.0;
        self.layer.borderColor = border.CGColor;
    }];
}
@end

// MARK: - Custom Panel with Cmd+1..9 & Esc Handling

@interface CCHistoryPanel : NSPanel
@property(nonatomic, copy) BOOL (^onKeyShortcut)(NSEvent *event);
@end

@implementation CCHistoryPanel
- (BOOL)canBecomeKeyWindow { return YES; }
- (void)sendEvent:(NSEvent *)event {
    if (event.type == NSEventTypeKeyDown && self.onKeyShortcut) {
        if (self.onKeyShortcut(event)) return;
    }
    [super sendEvent:event];
}
@end

// MARK: - Custom Rounded Selection Row View

@interface CCHistoryRowView : NSTableRowView
@end

@implementation CCHistoryRowView
- (void)drawSelectionInRect:(NSRect)dirtyRect {
    if (self.selectionHighlightStyle == NSTableViewSelectionHighlightStyleNone) return;
    NSRect inset = NSInsetRect(self.bounds, 8, 2);
    NSBezierPath *path = [NSBezierPath bezierPathWithRoundedRect:inset xRadius:9 yRadius:9];
    [[[NSColor controlAccentColor] colorWithAlphaComponent:0.15] setFill];
    [path fill];
    [[[NSColor controlAccentColor] colorWithAlphaComponent:0.32] setStroke];
    path.lineWidth = 0.85;
    [path stroke];
}
- (NSBackgroundStyle)interiorBackgroundStyle {
    return NSBackgroundStyleNormal;
}
@end

// MARK: - Rich View-Based Row Cell (Thumbnail / SF Symbol Tile + 2-Line Hierarchy + Cmd-N Hint)

@interface CCHistoryCellView : NSTableCellView
@property(nonatomic, strong) CCSurfaceBox *tileBox;
@property(nonatomic, strong) NSImageView *thumbImageView;
@property(nonatomic, strong) NSImageView *symbolImageView;
@property(nonatomic, strong) NSTextField *titleLabel;
@property(nonatomic, strong) NSTextField *metaLabel;
@property(nonatomic, strong) NSTextField *shortcutLabel;
@end

@implementation CCHistoryCellView
- (instancetype)initWithFrame:(NSRect)frameRect {
    self = [super initWithFrame:frameRect];
    if (!self) return nil;

    self.tileBox = [[CCSurfaceBox alloc] initWithFrame:NSMakeRect(16, 7, 36, 36)];
    self.tileBox.cornerRadiusValue = 8.0;
    self.tileBox.fillAlpha = 1.0;
    self.tileBox.borderAlpha = 0.45;
    [self addSubview:self.tileBox];

    self.thumbImageView = [[NSImageView alloc] initWithFrame:self.tileBox.bounds];
    self.thumbImageView.imageScaling = NSImageScaleAxesIndependently;
    self.thumbImageView.hidden = YES;
    [self.tileBox addSubview:self.thumbImageView];

    self.symbolImageView = [[NSImageView alloc] initWithFrame:NSMakeRect(8, 8, 20, 20)];
    self.symbolImageView.imageScaling = NSImageScaleProportionallyDown;
    self.symbolImageView.hidden = YES;
    [self.tileBox addSubview:self.symbolImageView];

    self.titleLabel = [NSTextField labelWithString:@""];
    self.titleLabel.frame = NSMakeRect(62, 25, 224, 18);
    self.titleLabel.font = [NSFont systemFontOfSize:13 weight:NSFontWeightMedium];
    self.titleLabel.textColor = [NSColor labelColor];
    self.titleLabel.lineBreakMode = NSLineBreakByTruncatingTail;
    self.titleLabel.maximumNumberOfLines = 1;
    self.titleLabel.autoresizingMask = NSViewWidthSizable;
    [self addSubview:self.titleLabel];

    self.metaLabel = [NSTextField labelWithString:@""];
    self.metaLabel.frame = NSMakeRect(62, 8, 224, 15);
    self.metaLabel.font = [NSFont monospacedDigitSystemFontOfSize:11 weight:NSFontWeightRegular];
    self.metaLabel.textColor = [NSColor secondaryLabelColor];
    self.metaLabel.lineBreakMode = NSLineBreakByTruncatingTail;
    self.metaLabel.maximumNumberOfLines = 1;
    self.metaLabel.autoresizingMask = NSViewWidthSizable;
    [self addSubview:self.metaLabel];

    self.shortcutLabel = [NSTextField labelWithString:@""];
    self.shortcutLabel.frame = NSMakeRect(288, 17, 26, 16);
    self.shortcutLabel.alignment = NSTextAlignmentRight;
    self.shortcutLabel.font = [NSFont monospacedDigitSystemFontOfSize:10.5 weight:NSFontWeightMedium];
    self.shortcutLabel.textColor = [NSColor tertiaryLabelColor];
    self.shortcutLabel.autoresizingMask = NSViewMinXMargin;
    [self addSubview:self.shortcutLabel];

    return self;
}
@end

// MARK: - Instant 1-Click + Smooth Hover TableView

@interface CCHoverTable : NSTableView
@property(nonatomic, copy) void (^onHover)(NSInteger);
@property(nonatomic, copy) void (^onClickRow)(NSInteger);
@property(nonatomic, strong) NSTrackingArea *hoverArea;
@end

@implementation CCHoverTable
- (void)updateTrackingAreas {
    [super updateTrackingAreas];
    if (self.hoverArea) [self removeTrackingArea:self.hoverArea];
    self.hoverArea = [[NSTrackingArea alloc] initWithRect:NSZeroRect
        options:NSTrackingMouseMoved | NSTrackingActiveAlways | NSTrackingInVisibleRect
        owner:self userInfo:nil];
    [self addTrackingArea:self.hoverArea];
}
- (void)mouseMoved:(NSEvent *)event {
    NSInteger row = [self rowAtPoint:[self convertPoint:event.locationInWindow fromView:nil]];
    if (row >= 0 && self.onHover) self.onHover(row);
}
- (void)mouseDown:(NSEvent *)event {
    NSPoint pt = [self convertPoint:event.locationInWindow fromView:nil];
    NSInteger row = [self rowAtPoint:pt];
    if (row >= 0) {
        [self selectRowIndexes:[NSIndexSet indexSetWithIndex:(NSUInteger)row] byExtendingSelection:NO];
        if (self.onClickRow) {
            self.onClickRow(row);
        }
        return;
    }
    [super mouseDown:event];
}
@end

// MARK: - Main Controller

@interface CCHistoryController : NSObject <NSTableViewDataSource, NSTableViewDelegate, NSSearchFieldDelegate, NSWindowDelegate>
@property(nonatomic, strong) CCHistoryPanel *panel;
@property(nonatomic, strong) NSSearchField *search;
@property(nonatomic, strong) NSSegmentedControl *typeFilter;
@property(nonatomic, strong) NSTextField *countLabel;
@property(nonatomic, strong) CCHoverTable *table;

// Right Preview Card
@property(nonatomic, strong) CCSurfaceBox *previewCard;
@property(nonatomic, strong) NSImageView *previewHeaderIcon;
@property(nonatomic, strong) NSTextField *previewBadge;
@property(nonatomic, strong) NSTextField *previewMeta;
@property(nonatomic, strong) NSButton *contextActionButton;
@property(nonatomic, strong) NSTextView *previewText;
@property(nonatomic, strong) NSScrollView *previewScroll;

@property(nonatomic, strong) NSView *imagePreviewContainer;
@property(nonatomic, strong) CCSurfaceBox *imageMatte;
@property(nonatomic, strong) NSImageView *previewImage;
@property(nonatomic, strong) NSTextField *imageDimensionLabel;

@property(nonatomic, strong) NSView *filePreviewContainer;
@property(nonatomic, strong) CCSurfaceBox *fileIconBox;
@property(nonatomic, strong) NSImageView *fileIconView;
@property(nonatomic, strong) NSTextField *fileNameLabel;
@property(nonatomic, strong) NSTextField *fileMetaLabel;

@property(nonatomic, strong) NSView *emptyPreviewContainer;

// Footer
@property(nonatomic, strong) NSView *statusDot;
@property(nonatomic, strong) NSTextField *statusLabel;
@property(nonatomic, strong) NSButton *connToggleButton;
@property(nonatomic, strong) NSButton *moreButton;

// State
@property(nonatomic, strong) NSArray<NSDictionary *> *allItems;
@property(nonatomic, strong) NSArray<NSDictionary *> *visibleItems;
@property(nonatomic, strong) NSCache<NSString *, NSImage *> *thumbCache;
@property(nonatomic, copy) NSString *serverURL;
@property(nonatomic, copy) NSString *contextURLString;
@property(nonatomic, copy) NSString *contextImagePath;
@property(nonatomic, assign) BOOL isConnected;
@property(nonatomic, assign) BOOL isBusy;
@property(nonatomic, strong) NSRunningApplication *previousApp;

- (void)showItems:(NSArray<NSDictionary *> *)items status:(NSString *)status serverURL:(NSString *)serverURL;
- (void)reloadItems:(NSArray<NSDictionary *> *)items;
- (void)updateStatus:(NSString *)status;
- (void)applyCopyResult:(NSString *)message;
@end

@implementation CCHistoryController

- (instancetype)init {
    self = [super init];
    if (!self) return nil;

    self.thumbCache = [[NSCache alloc] init];
    self.thumbCache.countLimit = 48;

    const CGFloat W = 790.0;
    const CGFloat H = 512.0;
    const CGFloat HEADER_H = 52.0;
    const CGFloat FOOTER_H = 40.0;
    const CGFloat LEFT_W = 334.0;
    const CGFloat BODY_Y = FOOTER_H;
    const CGFloat BODY_H = H - HEADER_H - FOOTER_H;

    NSRect frame = NSMakeRect(0, 0, W, H);
    self.panel = [[CCHistoryPanel alloc] initWithContentRect:frame
        styleMask:NSWindowStyleMaskBorderless backing:NSBackingStoreBuffered defer:NO];
    self.panel.releasedWhenClosed = NO;
    self.panel.delegate = self;
    self.panel.level = NSStatusWindowLevel;
    self.panel.hasShadow = YES;
    self.panel.opaque = NO;
    self.panel.backgroundColor = [NSColor clearColor];
    self.panel.hidesOnDeactivate = YES;
    self.panel.acceptsMouseMovedEvents = YES;
    self.panel.collectionBehavior = NSWindowCollectionBehaviorCanJoinAllSpaces | NSWindowCollectionBehaviorFullScreenAuxiliary;

    __weak CCHistoryController *weakSelf = self;
    self.panel.onKeyShortcut = ^BOOL(NSEvent *event) {
        CCHistoryController *strongSelf = weakSelf;
        if (!strongSelf) return NO;
        // Esc closes immediately
        if (event.keyCode == 53) {
            [strongSelf hideAndReturnFocus];
            return YES;
        }
        // Cmd+1..9 copies row 0..8 immediately
        NSEventModifierFlags mods = event.modifierFlags & NSEventModifierFlagDeviceIndependentFlagsMask;
        if (mods == NSEventModifierFlagCommand) {
            NSString *chars = event.charactersIgnoringModifiers;
            if (chars.length == 1) {
                unichar ch = [chars characterAtIndex:0];
                if (ch >= '1' && ch <= '9') {
                    NSInteger idx = (NSInteger)(ch - '1');
                    if (idx < (NSInteger)strongSelf.visibleItems.count) {
                        [strongSelf triggerCopyAtRow:idx];
                        return YES;
                    }
                }
            }
        }
        return NO;
    };

    // Native Popover Vibrancy Shell
    NSVisualEffectView *background = [[NSVisualEffectView alloc] initWithFrame:frame];
    background.material = NSVisualEffectMaterialPopover;
    background.blendingMode = NSVisualEffectBlendingModeBehindWindow;
    background.state = NSVisualEffectStateActive;
    background.wantsLayer = YES;
    background.layer.cornerRadius = 14;
    background.layer.masksToBounds = YES;
    background.layer.borderWidth = 0.75;
    background.layer.borderColor = [[NSColor separatorColor] CGColor];
    self.panel.contentView = background;

    // ── Unified Top Header Bar (Search + Type Filter + Count) ──
    CGFloat headerY = H - HEADER_H;
    self.search = [[NSSearchField alloc] initWithFrame:NSMakeRect(14, headerY + 11, LEFT_W - 24, 30)];
    self.search.placeholderString = @"搜索历史记录…";
    self.search.font = [NSFont systemFontOfSize:13];
    self.search.delegate = self;
    [background addSubview:self.search];

    self.typeFilter = [NSSegmentedControl segmentedControlWithLabels:@[@"全部", @"文本", @"图片", @"文件"]
                                                        trackingMode:NSSegmentSwitchTrackingSelectOne
                                                              target:self
                                                              action:@selector(filterChanged:)];
    self.typeFilter.frame = NSMakeRect(LEFT_W + 14, headerY + 14, 240, 24);
    self.typeFilter.controlSize = NSControlSizeRegular;
    self.typeFilter.selectedSegment = 0;
    [background addSubview:self.typeFilter];

    self.countLabel = [NSTextField labelWithString:@"0 条"];
    self.countLabel.frame = NSMakeRect(W - 124, headerY + 17, 108, 18);
    self.countLabel.alignment = NSTextAlignmentRight;
    self.countLabel.font = [NSFont monospacedDigitSystemFontOfSize:11.5 weight:NSFontWeightMedium];
    self.countLabel.textColor = [NSColor secondaryLabelColor];
    [background addSubview:self.countLabel];

    NSBox *headerDivider = [[NSBox alloc] initWithFrame:NSMakeRect(0, headerY, W, 1)];
    headerDivider.boxType = NSBoxSeparator;
    [background addSubview:headerDivider];

    // ── Left History List (Rich View-Based 1-Click-to-Copy) ──
    NSScrollView *historyScroll = [[NSScrollView alloc] initWithFrame:NSMakeRect(0, BODY_Y, LEFT_W, BODY_H)];
    historyScroll.hasVerticalScroller = YES;
    historyScroll.drawsBackground = NO;
    historyScroll.scrollerStyle = NSScrollerStyleOverlay;
    historyScroll.contentInsets = NSEdgeInsetsMake(6, 0, 6, 0);
    historyScroll.automaticallyAdjustsContentInsets = NO;

    self.table = [[CCHoverTable alloc] initWithFrame:historyScroll.bounds];
    if (@available(macOS 11.0, *)) {
        self.table.style = NSTableViewStylePlain;
    }
    NSTableColumn *column = [[NSTableColumn alloc] initWithIdentifier:@"history"];
    column.width = LEFT_W;
    column.resizingMask = NSTableColumnAutoresizingMask;
    [self.table addTableColumn:column];
    self.table.headerView = nil;
    self.table.rowHeight = 50;
    self.table.intercellSpacing = NSMakeSize(0, 2);
    self.table.backgroundColor = [NSColor clearColor];
    self.table.selectionHighlightStyle = NSTableViewSelectionHighlightStyleRegular;
    self.table.dataSource = self;
    self.table.delegate = self;
    self.table.onHover = ^(NSInteger row) {
        CCHistoryController *strongSelf = weakSelf;
        if (strongSelf && row >= 0 && row != strongSelf.table.selectedRow) {
            [strongSelf.table selectRowIndexes:[NSIndexSet indexSetWithIndex:(NSUInteger)row] byExtendingSelection:NO];
        }
    };
    self.table.onClickRow = ^(NSInteger row) {
        CCHistoryController *strongSelf = weakSelf;
        if (strongSelf) {
            [strongSelf triggerCopyAtRow:row];
        }
    };
    historyScroll.documentView = self.table;
    [background addSubview:historyScroll];

    // Vertical divider
    NSBox *vertDivider = [[NSBox alloc] initWithFrame:NSMakeRect(LEFT_W, BODY_Y, 1, BODY_H)];
    vertDivider.boxType = NSBoxSeparator;
    [background addSubview:vertDivider];

    // ── Right Elevated Preview Card ──
    CGFloat cardPad = 14.0;
    NSRect cardFrame = NSMakeRect(LEFT_W + 1 + cardPad, BODY_Y + cardPad, W - LEFT_W - 1 - cardPad * 2, BODY_H - cardPad * 2);
    self.previewCard = [[CCSurfaceBox alloc] initWithFrame:cardFrame];
    self.previewCard.cornerRadiusValue = 11.0;
    self.previewCard.fillAlpha = 0.56;
    self.previewCard.borderAlpha = 0.58;
    [background addSubview:self.previewCard];

    CGFloat cw = cardFrame.size.width;
    CGFloat ch = cardFrame.size.height;
    CGFloat cardHeaderH = 40.0;

    // Preview Card Header Strip
    self.previewHeaderIcon = [[NSImageView alloc] initWithFrame:NSMakeRect(14, ch - 28, 16, 16)];
    self.previewHeaderIcon.imageScaling = NSImageScaleProportionallyDown;
    [self.previewCard addSubview:self.previewHeaderIcon];

    self.previewBadge = [NSTextField labelWithString:@"文本"];
    self.previewBadge.frame = NSMakeRect(36, ch - 29, 44, 18);
    self.previewBadge.font = [NSFont systemFontOfSize:12 weight:NSFontWeightSemibold];
    self.previewBadge.textColor = [NSColor labelColor];
    [self.previewCard addSubview:self.previewBadge];

    self.previewMeta = [NSTextField labelWithString:@""];
    self.previewMeta.frame = NSMakeRect(80, ch - 28, cw - 178, 16);
    self.previewMeta.font = [NSFont monospacedDigitSystemFontOfSize:11.5 weight:NSFontWeightRegular];
    self.previewMeta.textColor = [NSColor secondaryLabelColor];
    self.previewMeta.lineBreakMode = NSLineBreakByTruncatingTail;
    [self.previewCard addSubview:self.previewMeta];

    self.contextActionButton = [NSButton buttonWithTitle:@"打开原图" target:self action:@selector(performContextAction:)];
    self.contextActionButton.bezelStyle = NSBezelStyleRounded;
    self.contextActionButton.controlSize = NSControlSizeSmall;
    self.contextActionButton.frame = NSMakeRect(cw - 92, ch - 31, 80, 22);
    self.contextActionButton.hidden = YES;
    [self.previewCard addSubview:self.contextActionButton];

    NSBox *cardHeaderLine = [[NSBox alloc] initWithFrame:NSMakeRect(0, ch - cardHeaderH, cw, 1)];
    cardHeaderLine.boxType = NSBoxSeparator;
    [self.previewCard addSubview:cardHeaderLine];

    NSRect contentFrame = NSMakeRect(0, 0, cw, ch - cardHeaderH);

    // 1) Text / Code / URL Preview
    self.previewScroll = [[NSScrollView alloc] initWithFrame:contentFrame];
    self.previewScroll.hasVerticalScroller = YES;
    self.previewScroll.drawsBackground = NO;
    self.previewScroll.scrollerStyle = NSScrollerStyleOverlay;
    self.previewText = [[NSTextView alloc] initWithFrame:self.previewScroll.bounds];
    self.previewText.editable = NO;
    self.previewText.selectable = YES;
    self.previewText.drawsBackground = NO;
    self.previewText.textContainerInset = NSMakeSize(14, 14);
    self.previewText.verticallyResizable = YES;
    self.previewText.textContainer.widthTracksTextView = YES;
    self.previewText.autoresizingMask = NSViewWidthSizable;
    self.previewScroll.documentView = self.previewText;
    [self.previewCard addSubview:self.previewScroll];

    // 2) Image Preview Container (centered matte + aspect-fit rounded image + pixel dimensions)
    self.imagePreviewContainer = [[NSView alloc] initWithFrame:contentFrame];
    self.imagePreviewContainer.hidden = YES;
    self.imageMatte = [[CCSurfaceBox alloc] initWithFrame:NSMakeRect(16, 40, cw - 32, contentFrame.size.height - 56)];
    self.imageMatte.cornerRadiusValue = 9.0;
    self.imageMatte.customFillColor = [[NSColor labelColor] colorWithAlphaComponent:0.045];
    self.imageMatte.borderAlpha = 0.35;
    [self.imagePreviewContainer addSubview:self.imageMatte];

    self.previewImage = [[NSImageView alloc] initWithFrame:NSInsetRect(self.imageMatte.bounds, 10, 10)];
    self.previewImage.imageScaling = NSImageScaleProportionallyUpOrDown;
    self.previewImage.wantsLayer = YES;
    self.previewImage.layer.cornerRadius = 6;
    self.previewImage.layer.masksToBounds = YES;
    [self.imageMatte addSubview:self.previewImage];

    self.imageDimensionLabel = [NSTextField labelWithString:@""];
    self.imageDimensionLabel.frame = NSMakeRect(16, 12, cw - 32, 18);
    self.imageDimensionLabel.alignment = NSTextAlignmentCenter;
    self.imageDimensionLabel.font = [NSFont monospacedDigitSystemFontOfSize:11.5 weight:NSFontWeightMedium];
    self.imageDimensionLabel.textColor = [NSColor secondaryLabelColor];
    [self.imagePreviewContainer addSubview:self.imageDimensionLabel];
    [self.previewCard addSubview:self.imagePreviewContainer];

    // 3) File Preview Container (clean centered file card)
    self.filePreviewContainer = [[NSView alloc] initWithFrame:contentFrame];
    self.filePreviewContainer.hidden = YES;
    CGFloat fMidY = contentFrame.size.height * 0.5;
    self.fileIconBox = [[CCSurfaceBox alloc] initWithFrame:NSMakeRect((cw - 68) * 0.5, fMidY + 12, 68, 68)];
    self.fileIconBox.cornerRadiusValue = 16.0;
    self.fileIconBox.customFillColor = [[NSColor systemOrangeColor] colorWithAlphaComponent:0.13];
    self.fileIconBox.customBorderColor = [[NSColor systemOrangeColor] colorWithAlphaComponent:0.28];
    [self.filePreviewContainer addSubview:self.fileIconBox];

    self.fileIconView = [[NSImageView alloc] initWithFrame:NSMakeRect(16, 16, 36, 36)];
    self.fileIconView.imageScaling = NSImageScaleProportionallyDown;
    self.fileIconView.image = ccSymbolImage(@"doc.fill", 28, NSFontWeightMedium, [NSColor systemOrangeColor]);
    [self.fileIconBox addSubview:self.fileIconView];

    self.fileNameLabel = [NSTextField labelWithString:@""];
    self.fileNameLabel.frame = NSMakeRect(24, fMidY - 26, cw - 48, 22);
    self.fileNameLabel.alignment = NSTextAlignmentCenter;
    self.fileNameLabel.font = [NSFont systemFontOfSize:14 weight:NSFontWeightSemibold];
    self.fileNameLabel.textColor = [NSColor labelColor];
    self.fileNameLabel.lineBreakMode = NSLineBreakByTruncatingMiddle;
    [self.filePreviewContainer addSubview:self.fileNameLabel];

    self.fileMetaLabel = [NSTextField labelWithString:@""];
    self.fileMetaLabel.frame = NSMakeRect(24, fMidY - 52, cw - 48, 20);
    self.fileMetaLabel.alignment = NSTextAlignmentCenter;
    self.fileMetaLabel.font = [NSFont monospacedDigitSystemFontOfSize:12 weight:NSFontWeightRegular];
    self.fileMetaLabel.textColor = [NSColor secondaryLabelColor];
    [self.filePreviewContainer addSubview:self.fileMetaLabel];

    NSTextField *fileHint = [NSTextField labelWithString:@"文件历史仅保留传输摘要（文本与图片支持单击即复制）"];
    fileHint.frame = NSMakeRect(24, fMidY - 82, cw - 48, 18);
    fileHint.alignment = NSTextAlignmentCenter;
    fileHint.font = [NSFont systemFontOfSize:11.5 weight:NSFontWeightRegular];
    fileHint.textColor = [NSColor tertiaryLabelColor];
    [self.filePreviewContainer addSubview:fileHint];
    [self.previewCard addSubview:self.filePreviewContainer];

    // 4) Empty Preview Container
    self.emptyPreviewContainer = [[NSView alloc] initWithFrame:contentFrame];
    self.emptyPreviewContainer.hidden = YES;
    NSImageView *emptyIcon = [[NSImageView alloc] initWithFrame:NSMakeRect((cw - 40) * 0.5, fMidY + 18, 40, 40)];
    emptyIcon.imageScaling = NSImageScaleProportionallyDown;
    emptyIcon.image = ccSymbolImage(@"doc.on.clipboard", 30, NSFontWeightLight, [NSColor tertiaryLabelColor]);
    [self.emptyPreviewContainer addSubview:emptyIcon];

    NSTextField *emptyTitle = [NSTextField labelWithString:@"暂无匹配的剪贴板记录"];
    emptyTitle.frame = NSMakeRect(24, fMidY - 14, cw - 48, 20);
    emptyTitle.alignment = NSTextAlignmentCenter;
    emptyTitle.font = [NSFont systemFontOfSize:13.5 weight:NSFontWeightMedium];
    emptyTitle.textColor = [NSColor secondaryLabelColor];
    [self.emptyPreviewContainer addSubview:emptyTitle];

    NSTextField *emptySub = [NSTextField labelWithString:@"在任意设备复制文字、截图或文件后，这里会实时同步显示"];
    emptySub.frame = NSMakeRect(24, fMidY - 40, cw - 48, 18);
    emptySub.alignment = NSTextAlignmentCenter;
    emptySub.font = [NSFont systemFontOfSize:11.5 weight:NSFontWeightRegular];
    emptySub.textColor = [NSColor tertiaryLabelColor];
    [self.emptyPreviewContainer addSubview:emptySub];
    [self.previewCard addSubview:self.emptyPreviewContainer];

    // ── Decluttered Bottom Footer Bar ──
    NSBox *footerDivider = [[NSBox alloc] initWithFrame:NSMakeRect(0, FOOTER_H, W, 1)];
    footerDivider.boxType = NSBoxSeparator;
    [background addSubview:footerDivider];

    self.statusDot = [[NSView alloc] initWithFrame:NSMakeRect(16, 16, 8, 8)];
    self.statusDot.wantsLayer = YES;
    self.statusDot.layer.cornerRadius = 4.0;
    self.statusDot.layer.backgroundColor = [NSColor secondaryLabelColor].CGColor;
    [background addSubview:self.statusDot];

    self.statusLabel = [NSTextField labelWithString:@"未连接"];
    self.statusLabel.frame = NSMakeRect(30, 11, 210, 18);
    self.statusLabel.font = [NSFont systemFontOfSize:12 weight:NSFontWeightMedium];
    self.statusLabel.textColor = [NSColor secondaryLabelColor];
    self.statusLabel.lineBreakMode = NSLineBreakByTruncatingTail;
    [background addSubview:self.statusLabel];

    NSTextField *shortcutHint = [NSTextField labelWithString:@"单击即复制 · ⌘1–9 快选 · ↵ 回填 · Esc"];
    shortcutHint.frame = NSMakeRect(264, 11, 366, 18);
    shortcutHint.alignment = NSTextAlignmentRight;
    shortcutHint.font = [NSFont monospacedDigitSystemFontOfSize:11 weight:NSFontWeightRegular];
    shortcutHint.textColor = [NSColor tertiaryLabelColor];
    [background addSubview:shortcutHint];

    self.connToggleButton = [NSButton buttonWithTitle:@"连接" target:self action:@selector(toggleConnection:)];
    self.connToggleButton.bezelStyle = NSBezelStyleRounded;
    self.connToggleButton.controlSize = NSControlSizeSmall;
    self.connToggleButton.frame = NSMakeRect(W - 144, 8, 72, 24);
    [background addSubview:self.connToggleButton];

    self.moreButton = [NSButton buttonWithTitle:@"更多 ▾" target:self action:@selector(showMoreMenu:)];
    self.moreButton.bezelStyle = NSBezelStyleRounded;
    self.moreButton.controlSize = NSControlSizeSmall;
    self.moreButton.frame = NSMakeRect(W - 66, 8, 54, 24);
    [background addSubview:self.moreButton];

    return self;
}

// MARK: - Window Lifecycle

- (void)showItems:(NSArray<NSDictionary *> *)items status:(NSString *)status serverURL:(NSString *)serverURL {
    if (self.panel.visible) {
        [self hideAndReturnFocus];
        return;
    }
    self.previousApp = [NSWorkspace sharedWorkspace].frontmostApplication;
    self.allItems = items ?: @[];
    self.serverURL = serverURL ?: @"";
    self.search.stringValue = @"";
    self.typeFilter.selectedSegment = 0;
    [self updateStatus:status];
    [self filterItems];

    NSPoint mouse = [NSEvent mouseLocation];
    NSScreen *screen = [NSScreen mainScreen];
    for (NSScreen *candidate in [NSScreen screens]) {
        if (NSPointInRect(mouse, candidate.frame)) {
            screen = candidate;
            break;
        }
    }
    NSRect available = screen.visibleFrame;
    NSSize size = self.panel.frame.size;
    CGFloat x = MAX(NSMinX(available) + 10, MIN(mouse.x - size.width * 0.72, NSMaxX(available) - size.width - 10));
    [self.panel setFrameOrigin:NSMakePoint(x, NSMaxY(available) - size.height - 6)];
    if (NSApp.activationPolicy == NSApplicationActivationPolicyProhibited) {
        [NSApp setActivationPolicy:NSApplicationActivationPolicyAccessory];
    }
    [NSApp activateIgnoringOtherApps:YES];
    [self.panel makeKeyAndOrderFront:nil];
    [self.panel makeFirstResponder:self.search];
}

- (void)reloadItems:(NSArray<NSDictionary *> *)items {
    self.allItems = items ?: @[];
    [self filterItems];
}

- (void)hideAndReturnFocus {
    [self.panel orderOut:nil];
    if (self.previousApp && self.previousApp.processIdentifier != [[NSProcessInfo processInfo] processIdentifier]) {
        [self.previousApp activateWithOptions:0];
    }
}

- (void)windowDidResignKey:(NSNotification *)notification {
    [self.panel orderOut:nil];
}

// MARK: - Connection Status

- (void)updateStatus:(NSString *)status {
    NSString *value = status ?: @"Disconnected";
    self.isConnected = [value isEqualToString:@"Connected ✓"];
    self.isBusy = [value isEqualToString:@"Connecting..."] || [value isEqualToString:@"Reconnecting..."];

    NSColor *dotColor = [NSColor tertiaryLabelColor];
    if (self.isConnected) {
        dotColor = [NSColor systemGreenColor];
        self.statusLabel.stringValue = @"已连接 · E2EE 实时同步";
        self.statusLabel.textColor = [NSColor secondaryLabelColor];
        self.connToggleButton.title = @"断开连接";
        self.connToggleButton.enabled = YES;
    } else if (self.isBusy) {
        dotColor = [NSColor systemOrangeColor];
        self.statusLabel.stringValue = @"正在连接服务端…";
        self.statusLabel.textColor = [NSColor systemOrangeColor];
        self.connToggleButton.title = @"连接中…";
        self.connToggleButton.enabled = NO;
    } else if ([value isEqualToString:@"Login Failed"]) {
        dotColor = [NSColor systemRedColor];
        self.statusLabel.stringValue = @"登录失败 · 请检查账号";
        self.statusLabel.textColor = [NSColor systemRedColor];
        self.connToggleButton.title = @"重试连接";
        self.connToggleButton.enabled = YES;
    } else {
        dotColor = [NSColor tertiaryLabelColor];
        self.statusLabel.stringValue = [value isEqualToString:@"Disconnected"] ? @"未连接" : value;
        self.statusLabel.textColor = [NSColor secondaryLabelColor];
        self.connToggleButton.title = @"立即连接";
        self.connToggleButton.enabled = YES;
    }
    self.statusDot.layer.backgroundColor = dotColor.CGColor;
}

// MARK: - Filtering & Search

- (void)filterChanged:(id)sender { [self filterItems]; }

- (BOOL)itemMatchesSelectedType:(NSDictionary *)item {
    NSInteger seg = self.typeFilter.selectedSegment;
    if (seg == 0) return YES;
    NSString *type = item[@"type"] ?: @"text";
    if (seg == 1) return [type isEqualToString:@"text"];
    if (seg == 2) return [type isEqualToString:@"image"];
    return ![type isEqualToString:@"text"] && ![type isEqualToString:@"image"];
}

- (void)filterItems {
    NSString *query = [self.search.stringValue stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];
    NSMutableArray *matches = [NSMutableArray array];
    for (NSDictionary *item in self.allItems) {
        if (![self itemMatchesSelectedType:item]) continue;
        NSString *text = item[@"text"] ?: @"";
        NSString *name = item[@"fileName"] ?: @"";
        NSString *preview = item[@"preview"] ?: @"";
        if (query.length &&
            ![text localizedCaseInsensitiveContainsString:query] &&
            ![name localizedCaseInsensitiveContainsString:query] &&
            ![preview localizedCaseInsensitiveContainsString:query]) {
            continue;
        }
        [matches addObject:item];
        if (matches.count == 50) break;
    }
    self.visibleItems = matches;
    if (matches.count == self.allItems.count) {
        self.countLabel.stringValue = [NSString stringWithFormat:@"%lu 条记录", (unsigned long)matches.count];
    } else {
        self.countLabel.stringValue = [NSString stringWithFormat:@"%lu / %lu 条", (unsigned long)matches.count, (unsigned long)self.allItems.count];
    }
    [self.table reloadData];
    if (matches.count) {
        [self.table selectRowIndexes:[NSIndexSet indexSetWithIndex:0] byExtendingSelection:NO];
        [self.table scrollRowToVisible:0];
        [self showPreview:0];
    } else {
        [self showEmptyPreview];
    }
}

// MARK: - NSTableViewDataSource & Delegate (View-Based)

- (NSInteger)numberOfRowsInTableView:(NSTableView *)tableView {
    return (NSInteger)self.visibleItems.count;
}

- (NSTableRowView *)tableView:(NSTableView *)tableView rowViewForRow:(NSInteger)row {
    CCHistoryRowView *rowView = [[CCHistoryRowView alloc] initWithFrame:NSZeroRect];
    return rowView;
}

- (NSImage *)thumbnailForPath:(NSString *)path {
    if (!path.length) return nil;
    NSImage *cached = [self.thumbCache objectForKey:path];
    if (cached) return cached;
    NSImage *thumb = ccCroppedThumbnail(path, NSMakeSize(72, 72));
    if (thumb) [self.thumbCache setObject:thumb forKey:path];
    return thumb;
}

- (NSView *)tableView:(NSTableView *)tableView viewForTableColumn:(NSTableColumn *)tableColumn row:(NSInteger)row {
    CCHistoryCellView *cell = [tableView makeViewWithIdentifier:@"ccRow" owner:self];
    if (!cell) {
        cell = [[CCHistoryCellView alloc] initWithFrame:NSMakeRect(0, 0, tableColumn.width, 50)];
        cell.identifier = @"ccRow";
    }
    if (row < 0 || row >= (NSInteger)self.visibleItems.count) return cell;

    NSDictionary *item = self.visibleItems[(NSUInteger)row];
    NSString *type = item[@"type"] ?: @"text";
    NSString *dir = item[@"direction"] ?: @"received";
    NSString *timeStr = item[@"timeLabel"] ?: @"";
    if (timeStr.length >= 5) timeStr = [timeStr substringToIndex:5];
    NSString *size = item[@"displaySize"] ?: @"";
    NSNumber *charCount = item[@"charCount"];
    NSString *dirArrow = [dir isEqualToString:@"sent"] ? @"↑" : ([dir isEqualToString:@"local"] ? @"·" : @"↓");

    NSString *title = @"";
    NSString *kindTag = @"文本";
    NSMutableArray<NSString *> *metaParts = [NSMutableArray array];

    if ([type isEqualToString:@"image"]) {
        NSString *imgPath = item[@"imagePath"] ?: @"";
        NSImage *thumb = [self thumbnailForPath:imgPath];
        if (thumb) {
            cell.thumbImageView.image = thumb;
            cell.thumbImageView.hidden = NO;
            cell.symbolImageView.hidden = YES;
            cell.tileBox.customFillColor = [[NSColor labelColor] colorWithAlphaComponent:0.06];
            cell.tileBox.customBorderColor = [[NSColor separatorColor] colorWithAlphaComponent:0.65];
        } else {
            cell.thumbImageView.hidden = YES;
            cell.symbolImageView.hidden = NO;
            cell.symbolImageView.image = ccSymbolImage(@"photo", 16, NSFontWeightMedium, [NSColor systemPurpleColor]);
            cell.tileBox.customFillColor = [[NSColor systemPurpleColor] colorWithAlphaComponent:0.14];
            cell.tileBox.customBorderColor = [[NSColor systemPurpleColor] colorWithAlphaComponent:0.25];
        }
        NSString *fileName = item[@"fileName"] ?: @"";
        NSString *preview = ccCleanSingleLine(item[@"preview"] ?: @"");
        if (fileName.length) {
            title = fileName;
        } else if (preview.length && ![preview isEqualToString:@"Image"] && ![preview isEqualToString:@"[图片]"]) {
            title = preview;
        } else {
            title = size.length ? [NSString stringWithFormat:@"剪贴板图片 (%@)", size] : @"剪贴板图片";
        }
        kindTag = @"图片";
        [metaParts addObject:[NSString stringWithFormat:@"%@ %@", dirArrow, kindTag]];
        if (timeStr.length) [metaParts addObject:timeStr];
        if (size.length) [metaParts addObject:size];
    } else if ([type isEqualToString:@"text"]) {
        NSString *fullText = item[@"text"] ?: item[@"preview"] ?: @"";
        BOOL isURL = ccIsURLText(fullText);
        BOOL isCode = !isURL && ccIsCodeText(fullText);
        cell.thumbImageView.hidden = YES;
        cell.symbolImageView.hidden = NO;
        if (isURL) {
            cell.symbolImageView.image = ccSymbolImage(@"link", 15, NSFontWeightMedium, [NSColor systemBlueColor]);
            cell.tileBox.customFillColor = [[NSColor systemBlueColor] colorWithAlphaComponent:0.13];
            cell.tileBox.customBorderColor = [[NSColor systemBlueColor] colorWithAlphaComponent:0.24];
            kindTag = @"链接";
        } else if (isCode) {
            cell.symbolImageView.image = ccSymbolImage(@"chevron.left.forwardslash.chevron.right", 14, NSFontWeightSemibold, [NSColor systemIndigoColor]);
            cell.tileBox.customFillColor = [[NSColor systemIndigoColor] colorWithAlphaComponent:0.13];
            cell.tileBox.customBorderColor = [[NSColor systemIndigoColor] colorWithAlphaComponent:0.24];
            kindTag = @"代码";
        } else {
            cell.symbolImageView.image = ccSymbolImage(@"doc.text", 15, NSFontWeightRegular, [NSColor secondaryLabelColor]);
            cell.tileBox.customFillColor = [[NSColor labelColor] colorWithAlphaComponent:0.065];
            cell.tileBox.customBorderColor = [[NSColor separatorColor] colorWithAlphaComponent:0.45];
            kindTag = @"文本";
        }
        title = ccCleanSingleLine(item[@"preview"] ?: fullText);
        if (!title.length) title = @"(空白文本)";

        [metaParts addObject:[NSString stringWithFormat:@"%@ %@", dirArrow, kindTag]];
        if (timeStr.length) [metaParts addObject:timeStr];
        if (isURL) {
            NSString *host = ccShortHost(fullText);
            if (host.length) [metaParts addObject:host];
        } else if (charCount.integerValue > 0) {
            [metaParts addObject:[NSString stringWithFormat:@"%ld 字", (long)charCount.integerValue]];
        }
    } else {
        cell.thumbImageView.hidden = YES;
        cell.symbolImageView.hidden = NO;
        cell.symbolImageView.image = ccSymbolImage(@"doc.fill", 15, NSFontWeightMedium, [NSColor systemOrangeColor]);
        cell.tileBox.customFillColor = [[NSColor systemOrangeColor] colorWithAlphaComponent:0.14];
        cell.tileBox.customBorderColor = [[NSColor systemOrangeColor] colorWithAlphaComponent:0.25];
        title = item[@"fileName"] ?: ccCleanSingleLine(item[@"preview"] ?: @"文件");
        kindTag = @"文件";
        [metaParts addObject:[NSString stringWithFormat:@"%@ %@", dirArrow, kindTag]];
        if (timeStr.length) [metaParts addObject:timeStr];
        if (size.length) [metaParts addObject:size];
    }

    cell.tileBox.needsDisplay = YES;
    cell.titleLabel.stringValue = title;
    cell.metaLabel.stringValue = [metaParts componentsJoinedByString:@" · "];
    cell.shortcutLabel.stringValue = (row < 9) ? [NSString stringWithFormat:@"⌘%ld", (long)(row + 1)] : @"";
    return cell;
}

- (void)tableViewSelectionDidChange:(NSNotification *)notification {
    [self showPreview:self.table.selectedRow];
}

// MARK: - Right Preview Rendering

- (void)showEmptyPreview {
    self.contextImagePath = nil;
    self.contextURLString = nil;
    self.contextActionButton.hidden = YES;
    self.previewHeaderIcon.image = ccSymbolImage(@"doc.on.clipboard", 14, NSFontWeightRegular, [NSColor tertiaryLabelColor]);
    self.previewBadge.stringValue = @"预览";
    self.previewMeta.stringValue = @"";
    self.previewScroll.hidden = YES;
    self.imagePreviewContainer.hidden = YES;
    self.filePreviewContainer.hidden = YES;
    self.emptyPreviewContainer.hidden = NO;
}

- (void)applyStyledPreviewText:(NSString *)text monospace:(BOOL)monospace tintColor:(NSColor *)tint {
    NSMutableParagraphStyle *para = [[NSMutableParagraphStyle alloc] init];
    para.lineSpacing = monospace ? 4.0 : 5.5;
    para.lineBreakMode = NSLineBreakByWordWrapping;
    NSFont *font = monospace
        ? [NSFont monospacedSystemFontOfSize:12.5 weight:NSFontWeightRegular]
        : [NSFont systemFontOfSize:13.5 weight:NSFontWeightRegular];
    NSDictionary *attrs = @{
        NSFontAttributeName: font,
        NSForegroundColorAttributeName: tint ?: [NSColor labelColor],
        NSParagraphStyleAttributeName: para,
    };
    NSAttributedString *attributed = [[NSAttributedString alloc] initWithString:text ?: @"" attributes:attrs];
    [self.previewText.textStorage setAttributedString:attributed];
    [self.previewText scrollRangeToVisible:NSMakeRange(0, 0)];
}

- (void)showPreview:(NSInteger)row {
    if (row < 0 || row >= (NSInteger)self.visibleItems.count) {
        [self showEmptyPreview];
        return;
    }

    NSDictionary *item = self.visibleItems[(NSUInteger)row];
    NSString *type = item[@"type"] ?: @"text";
    NSString *dir = item[@"direction"] ?: @"received";
    NSString *dirLabel = [dir isEqualToString:@"sent"] ? @"本机发送" : ([dir isEqualToString:@"local"] ? @"本机记录" : @"跨端接收");
    NSString *size = item[@"displaySize"] ?: @"";
    NSString *timeStr = item[@"timeLabel"] ?: @"";
    NSNumber *charCount = item[@"charCount"];

    self.emptyPreviewContainer.hidden = YES;
    self.contextImagePath = nil;
    self.contextURLString = nil;
    self.contextActionButton.hidden = YES;

    NSMutableArray<NSString *> *meta = [NSMutableArray arrayWithObject:dirLabel];
    if (timeStr.length) [meta addObject:timeStr];

    if ([type isEqualToString:@"image"]) {
        NSString *imgPath = item[@"imagePath"] ?: @"";
        NSImage *image = imgPath.length ? [[NSImage alloc] initWithContentsOfFile:imgPath] : nil;
        self.previewHeaderIcon.image = ccSymbolImage(@"photo", 14, NSFontWeightMedium, [NSColor systemPurpleColor]);
        self.previewBadge.stringValue = @"图片";
        if (size.length) [meta addObject:size];
        self.previewMeta.stringValue = [meta componentsJoinedByString:@" · "];

        if (image) {
            self.contextImagePath = imgPath;
            self.contextActionButton.title = @"打开原图";
            self.contextActionButton.hidden = NO;
            self.previewImage.image = image;
            NSString *px = ccImagePixelSummary(image);
            if (px.length && size.length) {
                self.imageDimensionLabel.stringValue = [NSString stringWithFormat:@"%@  ·  %@", px, size];
            } else if (px.length) {
                self.imageDimensionLabel.stringValue = px;
            } else {
                self.imageDimensionLabel.stringValue = size.length ? size : @"点击左侧条目直接复制图片";
            }
            self.previewScroll.hidden = YES;
            self.filePreviewContainer.hidden = YES;
            self.imagePreviewContainer.hidden = NO;
        } else {
            self.imagePreviewContainer.hidden = YES;
            self.filePreviewContainer.hidden = YES;
            self.previewScroll.hidden = NO;
            [self applyStyledPreviewText:@"历史图片缓存不可用，请重新在源设备复制该图片。" monospace:NO tintColor:[NSColor secondaryLabelColor]];
        }
        return;
    }

    if ([type isEqualToString:@"text"]) {
        NSString *text = item[@"text"] ?: item[@"preview"] ?: @"";
        BOOL isURL = ccIsURLText(text);
        BOOL isCode = !isURL && ccIsCodeText(text);
        if (charCount.integerValue > 0) {
            [meta addObject:[NSString stringWithFormat:@"%ld 字", (long)charCount.integerValue]];
        }
        if (isURL) {
            self.previewHeaderIcon.image = ccSymbolImage(@"link", 14, NSFontWeightMedium, [NSColor systemBlueColor]);
            self.previewBadge.stringValue = @"链接";
            self.contextURLString = [text stringByTrimmingCharactersInSet:[NSCharacterSet whitespaceAndNewlineCharacterSet]];
            self.contextActionButton.title = @"打开链接";
            self.contextActionButton.hidden = NO;
        } else if (isCode) {
            self.previewHeaderIcon.image = ccSymbolImage(@"chevron.left.forwardslash.chevron.right", 13, NSFontWeightSemibold, [NSColor systemIndigoColor]);
            self.previewBadge.stringValue = @"代码";
        } else {
            self.previewHeaderIcon.image = ccSymbolImage(@"doc.text", 14, NSFontWeightRegular, [NSColor secondaryLabelColor]);
            self.previewBadge.stringValue = @"文本";
        }
        self.previewMeta.stringValue = [meta componentsJoinedByString:@" · "];

        if ([item[@"legacy"] boolValue]) {
            text = [@"[旧版历史摘要]\n\n" stringByAppendingString:text];
        }
        if (text.length > 10000) {
            text = [[text substringToIndex:10000] stringByAppendingString:@"\n\n…（已截断显示，复制时保留完整原文）"];
        }
        self.imagePreviewContainer.hidden = YES;
        self.filePreviewContainer.hidden = YES;
        self.previewScroll.hidden = NO;
        [self applyStyledPreviewText:text monospace:(isCode || isURL) tintColor:(isURL ? [NSColor linkColor] : [NSColor labelColor])];
        return;
    }

    // File item
    self.previewHeaderIcon.image = ccSymbolImage(@"doc.fill", 14, NSFontWeightMedium, [NSColor systemOrangeColor]);
    self.previewBadge.stringValue = @"文件";
    if (size.length) [meta addObject:size];
    self.previewMeta.stringValue = [meta componentsJoinedByString:@" · "];

    self.previewScroll.hidden = YES;
    self.imagePreviewContainer.hidden = YES;
    self.filePreviewContainer.hidden = NO;
    self.fileNameLabel.stringValue = item[@"fileName"] ?: item[@"preview"] ?: @"未命名文件";
    self.fileMetaLabel.stringValue = size.length ? [NSString stringWithFormat:@"文件大小 · %@", size] : @"已同步剪贴板文件";
}

// MARK: - Search Keyboard Navigation

- (void)controlTextDidChange:(NSNotification *)notification { [self filterItems]; }

- (BOOL)control:(NSControl *)control textView:(NSTextView *)textView doCommandBySelector:(SEL)selector {
    NSInteger row = self.table.selectedRow;
    if (selector == @selector(moveDown:) || selector == @selector(moveUp:)) {
        NSInteger next = row + (selector == @selector(moveDown:) ? 1 : -1);
        if (next >= 0 && next < (NSInteger)self.visibleItems.count) {
            [self.table selectRowIndexes:[NSIndexSet indexSetWithIndex:(NSUInteger)next] byExtendingSelection:NO];
            [self.table scrollRowToVisible:next];
        }
        return YES;
    }
    if (selector == @selector(insertNewline:)) {
        [self triggerCopyAtRow:row];
        return YES;
    }
    if (selector == @selector(cancelOperation:)) {
        [self hideAndReturnFocus];
        return YES;
    }
    return NO;
}

// MARK: - Actions

- (void)triggerCopyAtRow:(NSInteger)row {
    if (row < 0 || row >= (NSInteger)self.visibleItems.count) return;
    NSString *itemID = self.visibleItems[(NSUInteger)row][@"id"];
    if (itemID) {
        ccHistoryCopy((char *)itemID.UTF8String);
    }
}

- (void)performContextAction:(id)sender {
    if (self.contextImagePath.length) {
        NSURL *url = [NSURL fileURLWithPath:self.contextImagePath];
        [self.panel orderOut:nil];
        [[NSWorkspace sharedWorkspace] openURL:url];
        return;
    }
    if (self.contextURLString.length) {
        NSURL *url = [NSURL URLWithString:self.contextURLString];
        if (url) {
            [self.panel orderOut:nil];
            [[NSWorkspace sharedWorkspace] openURL:url];
        }
    }
}

- (void)toggleConnection:(id)sender {
    if (self.isBusy) return;
    if (self.isConnected) {
        ccHistoryDisconnect();
    } else {
        ccHistoryConnect();
    }
}

- (void)showMoreMenu:(id)sender {
    NSMenu *menu = [[NSMenu alloc] initWithTitle:@"更多操作"];
    menu.autoenablesItems = NO;

    NSMenuItem *webItem = [[NSMenuItem alloc] initWithTitle:@"打开网页控制台" action:@selector(openWebConsole:) keyEquivalent:@""];
    webItem.target = self;
    webItem.enabled = (self.serverURL.length > 0);
    [menu addItem:webItem];

    NSMenuItem *clearItem = [[NSMenuItem alloc] initWithTitle:@"清空历史记录" action:@selector(clearAll:) keyEquivalent:@""];
    clearItem.target = self;
    clearItem.enabled = (self.allItems.count > 0);
    [menu addItem:clearItem];

    [menu addItem:[NSMenuItem separatorItem]];

    NSMenuItem *quitItem = [[NSMenuItem alloc] initWithTitle:@"退出 ClipCascade" action:@selector(quit:) keyEquivalent:@""];
    quitItem.target = self;
    [menu addItem:quitItem];

    NSPoint origin = NSMakePoint(0, NSHeight(self.moreButton.bounds) + 4);
    [menu popUpMenuPositioningItem:nil atLocation:origin inView:self.moreButton];
}

- (void)openWebConsole:(id)sender {
    if (!self.serverURL.length) return;
    NSURL *url = [NSURL URLWithString:self.serverURL];
    if (url) {
        [self.panel orderOut:nil];
        [[NSWorkspace sharedWorkspace] openURL:url];
    }
}

- (void)clearAll:(id)sender {
    ccHistoryClear();
}

- (void)quit:(id)sender {
    [self.panel orderOut:nil];
    ccHistoryQuit();
}

- (void)applyCopyResult:(NSString *)message {
    if (!message.length) {
        [self hideAndReturnFocus];
        return;
    }
    self.imagePreviewContainer.hidden = YES;
    self.filePreviewContainer.hidden = YES;
    self.emptyPreviewContainer.hidden = YES;
    self.previewScroll.hidden = NO;
    [self applyStyledPreviewText:message monospace:NO tintColor:[NSColor systemRedColor]];
}
@end

static CCHistoryController *historyController;

void CCShowHistory(const char *json, const char *status, const char *serverURL) {
    NSString *jsonString = [NSString stringWithUTF8String:json ?: "[]"];
    NSString *statusString = [NSString stringWithUTF8String:status ?: "Disconnected"];
    NSString *serverString = [NSString stringWithUTF8String:serverURL ?: ""];
    dispatch_async(dispatch_get_main_queue(), ^{
        if (!historyController) historyController = [[CCHistoryController alloc] init];
        NSData *data = [jsonString dataUsingEncoding:NSUTF8StringEncoding];
        id items = [NSJSONSerialization JSONObjectWithData:data options:0 error:nil];
        [historyController showItems:[items isKindOfClass:[NSArray class]] ? items : @[] status:statusString serverURL:serverString];
    });
}

void CCHistoryReload(const char *json) {
    NSString *jsonString = [NSString stringWithUTF8String:json ?: "[]"];
    dispatch_async(dispatch_get_main_queue(), ^{
        NSData *data = [jsonString dataUsingEncoding:NSUTF8StringEncoding];
        id items = [NSJSONSerialization JSONObjectWithData:data options:0 error:nil];
        [historyController reloadItems:[items isKindOfClass:[NSArray class]] ? items : @[]];
    });
}

void CCUpdateHistoryStatus(const char *status) {
    NSString *value = [NSString stringWithUTF8String:status ?: "Disconnected"];
    dispatch_async(dispatch_get_main_queue(), ^{ [historyController updateStatus:value]; });
}

void CCHistoryCopyResult(const char *message) {
    NSString *value = [NSString stringWithUTF8String:message ?: ""];
    dispatch_async(dispatch_get_main_queue(), ^{ [historyController applyCopyResult:value]; });
}
