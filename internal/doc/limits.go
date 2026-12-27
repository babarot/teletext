package doc

import (
	"time"

	"github.com/babarot/teletext/internal/text"
)

const (
	// maxBytes and maxLines are the largest document that is formatted.
	maxBytes = 8 << 20
	maxLines = 50_000
	// maxBlock is the largest part of a document that is parsed by itself: a
	// block at the top level, or an item of a list there. The parser takes up
	// to a second or two for a hard one, and cannot be stopped in it.
	maxBlock = 64 << 10
	// maxDepth is how many quotes, items, footnotes, definitions and details
	// can be in each other.
	maxDepth = 12
	// maxCells is how many cells a table may have, and maxAllCells all tables
	// together. A row is filled up to the number of columns, so there can be
	// far more than are written.
	maxCells    = 40_000
	maxAllCells = 400_000
	// maxContainers is how many quotes, items and so on the parser opens. A
	// megabyte can hold a million, for which it takes hundreds.
	maxContainers = 150_000
	// maxBlocks and maxMemory are how much is made of a document.
	maxBlocks = 200_000
	maxMemory = 100 << 20
	// maxURLs is how many bytes the links that use a definition may have. One
	// long address can be used by thousands.
	maxURLs = 2 << 20
	// maxDefLines is how many lines a paragraph of link definitions may have.
	maxDefLines = 2_000
	// maxTime is how long all parts may take together.
	maxTime = 10 * time.Second
	// maxName is the longest name of a file that stands for an image.
	maxName = 255
	// maxOpen is how many tags around blocks are kept track of at once.
	maxOpen = 64
)

// What the parts of a document take in memory, about.
const (
	blockSize = 400
	spanSize  = 20
	runSize   = 12
	cellSize  = 8
	linkSize  = 80
	imageSize = 104
	nameSize  = 200
)

// Why a part is shown as it is written.
var (
	whyLargeFile = text.Const("Document too large to format, shown as written")
	whyFailed    = text.Const("Could not be formatted, shown as written")
	whyLarge     = text.Const("Block too large to format, shown as written")
	whyDeep      = text.Const("Block nested too deeply to format, shown as written")
	whyMany      = text.Const("Too much to format, the rest is shown as written")
	whySlow      = text.Const("Takes too long to format, the rest is shown as written")
)
