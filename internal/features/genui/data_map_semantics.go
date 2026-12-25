package genui

import (
	"math"
	"sort"
	"strings"
	"unicode/utf8"
)

const dataMapMaxLatitude = 85.051129

func dataMapID(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok && strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= 200
}
func dataMapLabel(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok && utf8.RuneCountInString(s) <= 2000
}
func dataMapProjectable(lat float64) bool { return math.Abs(lat) <= dataMapMaxLatitude }

// Bounds use the complement of the largest empty longitude interval. Thus
// 179E/179W fits two degrees, rather than almost the whole world.
func dataMapBounds(points [][2]float64) (west, north, east, south float64, ok bool) {
	if len(points) == 0 {
		return
	}
	xs := make([]float64, 0, len(points))
	north, south = 1, 0
	for _, point := range points {
		x, y := dataMercator(point[0], point[1])
		x -= math.Floor(x)
		xs = append(xs, x)
		north, south = min(north, y), max(south, y)
	}
	sort.Float64s(xs)
	gap, start := -1.0, 0
	for i, x := range xs {
		next := xs[(i+1)%len(xs)]
		if i == len(xs)-1 {
			next++
		}
		if next-x > gap {
			gap, start = next-x, (i+1)%len(xs)
		}
	}
	west = xs[start]
	east = west + 1 - gap
	return west, north, east, south, true
}

// Reset is intentionally evaluated against the latest node, not the first
// rendered snapshot. Data updates preserve the camera until reset is requested.
func dataMapReset(st *dataMapState, node Node, locations []dataLocation, routes []dataRoute) {
	if lon, lat, ok := dataCoordinate(node.Any("center")); ok && dataMapProjectable(lat) {
		st.cx, st.cy = dataMercator(lon, lat)
		st.zoom = min(20, max(0, dataN(node.Any("zoom"), 10)))
		return
	}
	points := make([][2]float64, 0, len(locations))
	for _, l := range locations {
		points = append(points, [2]float64{l.lon, l.lat})
	}
	for _, route := range routes {
		points = append(points, route.points...)
	}
	west, north, east, south, ok := dataMapBounds(points)
	if !ok {
		st.cx, st.cy, st.zoom = .5, .5, min(20, max(0, dataN(node.Any("zoom"), 1)))
		return
	}
	st.cx, st.cy = (west+east)/2, (north+south)/2
	st.cx -= math.Floor(st.cx)
	maxZoom := min(20, max(0, dataN(node.Any("zoom"), 14)))
	w, h := float64(st.width), float64(st.height)
	if w <= 0 {
		w = 600
	}
	if h <= 0 {
		h = 320
	}
	zx, zy := maxZoom, maxZoom
	if east > west {
		zx = math.Log2(max(1, w-80) / (256 * (east - west)))
	}
	if south > north {
		zy = math.Log2(max(1, h-80) / (256 * (south - north)))
	}
	st.zoom = max(0, min(maxZoom, min(zx, zy)))
}

// Unwrap each waypoint relative to its predecessor, then shift the whole line
// near the camera. Never remove a waypoint or invent a segment across the globe.
func dataMapRoutePixels(st *dataMapState, route dataRoute) [][2]float32 {
	if len(route.points) == 0 {
		return nil
	}
	world := make([][2]float64, 0, len(route.points))
	for _, point := range route.points {
		x, y := dataMercator(point[0], point[1])
		if len(world) > 0 {
			x += math.Round(world[len(world)-1][0] - x)
		}
		world = append(world, [2]float64{x, y})
	}
	shift := math.Round(st.cx - (world[0][0]+world[len(world)-1][0])/2)
	size := 256 * math.Exp2(st.zoom)
	out := make([][2]float32, len(world))
	for i, point := range world {
		out[i] = [2]float32{st.width/2 + float32((point[0]+shift-st.cx)*size), st.height/2 + float32((point[1]-st.cy)*size)}
	}
	return out
}
