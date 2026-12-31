package handler

import (
	"net/http"
	"sort"
	"strings"

	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/facility/repository"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/internal/facility/service"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/eventtypes"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/geo"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/httpx"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/response"
	"github.com/tharunsureshnaidu/wed/marriage-hall-booking/pkg/venuetype"
)

// maxCompare matches the "SELECT VENUES TO COMPARE (MAX 3)" cap on the screen.
// Enforced server-side as well: an unbounded id list is a cheap way to pull the
// whole table in one request.
const maxCompare = 3

// Price units. A hotel quotes per night and a hall per event day, and the two
// are not the same quantity - three nights in a hotel is not a wedding.
//
// The API reports the unit and refuses to normalise. Dividing an event-day rate
// into a nightly one would make one venue look an order of magnitude cheaper
// for no reason a customer would recognise.
const (
	unitPerNight    = "PER_NIGHT"
	unitPerEventDay = "PER_EVENT_DAY"
)

type comparePrice struct {
	StartingPrice   *float64 `json:"startingPrice"`
	DiscountedPrice *float64 `json:"discountedPrice"`
	DiscountPercent *float64 `json:"discountPercent"`
	DiscountLabel   *string  `json:"discountLabel"`
	HasDiscount     bool     `json:"hasDiscount"`
	// Unit is what the number means, and Display is the label the card prints
	// under it ("per night" / "per event day").
	Unit    string `json:"unit"`
	Display string `json:"unitLabel"`
}

type compareVenue struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Type        string  `json:"type"`
	Description *string `json:"description"`
	City        *string `json:"city"`
	Address     *string `json:"fullAddress"`
	State       *string `json:"state"`
	Zipcode     *string `json:"zipcode"`
	Country     *string `json:"country"`
	CoverImage  *string `json:"coverImage"`

	Status      string  `json:"status"`
	IsVerified  bool    `json:"isVerified"`
	IsFeatured  bool    `json:"isFeatured"`
	AvgRating   float64 `json:"avgRating"`
	ReviewCount int     `json:"reviewCount"`
	StarRating  *int    `json:"starRating"`

	StartingPrice           *float64 `json:"startingPrice"`
	DiscountPercent         *float64 `json:"discountPercent"`
	DiscountLabel           *string  `json:"discountLabel"`
	DiscountedPrice         *float64 `json:"discountedPrice"`
	HasDiscount             bool     `json:"hasDiscount"`
	AdminDiscountCouponCode *string  `json:"adminDiscountCouponCode"`
	AdminDiscountPrice      *float64 `json:"adminDiscountPrice"`
	AdminDiscountPercentage *float64 `json:"adminDiscountPercentage"`

	Price comparePrice `json:"price"`

	CheckInTime      *string  `json:"checkInTime"`
	CheckOutTime     *string  `json:"checkOutTime"`
	CoupleFriendly   *bool    `json:"coupleFriendly"`
	LocalIdAccepted  *bool    `json:"localIdAccepted"`
	CapacityPax      *int     `json:"capacityPax"`
	AreaSqft         *int     `json:"areaSqft"`
	BasePricePerDay  *float64 `json:"basePricePerDay"`
	SeatingCapacity  *int     `json:"seatingCapacity"`
	FloatingCapacity *int     `json:"floatingCapacity"`
	MinBookingSize   *int     `json:"minBookingSize"`

	Lat *float64 `json:"lat"`
	Lng *float64 `json:"lng"`

	// DistanceKm is how far this venue is from the caller, when the app sent
	// its live location as ?lat=&lng=. nil when it did not, or when the venue
	// has no coordinates - never 0, which would read as "you are here".
	DistanceKm *float64 `json:"distanceKm"`

	EventCodes []string               `json:"eventCodes"`
	Events     []eventtypes.EventType `json:"events"`
	Policies   []repository.Policy    `json:"policies"`
	Faqs       []repository.FAQ       `json:"faqs"`
	Reviews    []repository.Review    `json:"reviews"`
	Images     []repository.Image     `json:"images"`
	Amenities  []repository.Amenity   `json:"amenities"`

	// AmenityCodes is what the matrix is built from; the full objects stay out
	// of the per-venue block so the same amenity is not repeated three times.
	AmenityCodes []string `json:"amenityCodes"`

	// Missing names the attributes this venue does not publish, so the client
	// can render a dash instead of a zero. Half the hotels have no price and
	// 16 of 43 halls have no capacity - this is the common case, not an edge.
	Missing []string `json:"missing"`
}

// compareAmenityRow is one line of the comparison matrix: an amenity and whether each
// venue has it, in the same order as the venues array.
type compareAmenityRow struct {
	Code    string `json:"code"`
	Name    string `json:"name"`
	Present []bool `json:"present"`
	// AllHave and NoneHave let the client collapse the rows that do not
	// differentiate - the point of the screen is the differences.
	AllHave  bool `json:"allHave"`
	NoneHave bool `json:"noneHave"`
}

// compareVenues is POST /api/v1/facilities/compare and POST /api/v1/venues/compare
//
// Supports comparing 2 or 3 venues of the same type (Hotels or Marriage Halls).
// Mixed comparisons (e.g. Hotel + Marriage Hall) are rejected.
func (h *Handler) compareVenues(w http.ResponseWriter, r *http.Request) {
	var req service.CompareRequest
	if !httpx.Decode(w, r, &req) {
		return
	}

	if here := geo.Parse(r); here.OK {
		req.UserLat = &here.Lat
		req.UserLng = &here.Lng
	}

	if req.EventType == "" {
		req.EventType = r.URL.Query().Get("eventType")
		if req.EventType == "" {
			req.EventType = r.URL.Query().Get("event_type")
		}
	}

	svc := h.compareSvc
	if svc == nil {
		svc = service.NewCompareService(h.repo)
	}

	resp, err := svc.Compare(r.Context(), req)
	if err != nil {
		httpx.Fail(w, err)
		return
	}

	response.OK(w, "Venues retrieved for comparison successfully", resp)
}

// compare is GET /api/v1/facilities/compare?ids=a,b,c or ?type=hotel&venue_ids=a,b
//
// Public, like the rest of the facility reads: comparing venues is something a
// visitor does before signing up.
func (h *Handler) compare(w http.ResponseWriter, r *http.Request) {
	reqType := r.URL.Query().Get("type")
	eventType := strings.TrimSpace(r.URL.Query().Get("eventType"))
	if eventType == "" {
		eventType = strings.TrimSpace(r.URL.Query().Get("event_type"))
	}
	venueIDsRaw := r.URL.Query().Get("venue_ids")
	if venueIDsRaw == "" {
		venueIDsRaw = r.URL.Query().Get("ids")
	}

	var userLat, userLng *float64
	if here := geo.Parse(r); here.OK {
		userLat = &here.Lat
		userLng = &here.Lng
	}

	if reqType != "" {
		parts := strings.Split(venueIDsRaw, ",")
		cleanParts := make([]string, 0, len(parts))
		for _, p := range parts {
			trimmed := strings.TrimSpace(p)
			if trimmed != "" {
				cleanParts = append(cleanParts, trimmed)
			}
		}

		svc := h.compareSvc
		if svc == nil {
			svc = service.NewCompareService(h.repo)
		}
		resp, err := svc.Compare(r.Context(), service.CompareRequest{
			Type:      reqType,
			EventType: eventType,
			VenueIDs:  cleanParts,
			UserLat:   userLat,
			UserLng:   userLng,
		})
		if err != nil {
			httpx.Fail(w, err)
			return
		}
		response.OK(w, "Venues retrieved for comparison successfully", resp)
		return
	}

	ids, errMsg := parseCompareIDs(venueIDsRaw)
	if errMsg != "" {
		response.Error(w, http.StatusBadRequest, errMsg, "VALIDATION_ERROR")
		return
	}

	found, err := h.repo.ByIDs(r.Context(), ids)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	// Every requested id must resolve. Silently comparing two venues when three
	// were asked for would leave the client rendering a column it has no data
	// for, with no way to tell which id was wrong.
	if len(found) != len(ids) {
		response.Error(w, http.StatusNotFound,
			"One or more venues could not be found", "FACILITY_NOT_FOUND")
		return
	}

	// If all found venues are of the same type, use CompareService for full rich comparison
	if !mixedTypes(found) && len(found) >= 2 {
		detectedType := "hall"
		if found[0].Type == "HOTEL" {
			detectedType = "hotel"
		}
		svc := h.compareSvc
		if svc == nil {
			svc = service.NewCompareService(h.repo)
		}
		resp, err := svc.Compare(r.Context(), service.CompareRequest{
			Type:      detectedType,
			EventType: eventType,
			VenueIDs:  ids,
			UserLat:   userLat,
			UserLng:   userLng,
		})
		if err == nil {
			response.OK(w, "Venues retrieved for comparison successfully", resp)
			return
		}
	}

	here := geo.Parse(r)
	venues := make([]compareVenue, 0, len(found))
	for _, f := range found {
		v := toCompareVenue(f)
		v.DistanceKm = here.DistanceFrom(f.Lat, f.Lng)
		venues = append(venues, v)
	}

	response.OK(w, "Venues compared successfully", map[string]any{
		"venues":    venues,
		"amenities": amenityMatrix(found),
		// mixedTypes tells the client to show the "Hotel vs Marriage Hall Mode"
		// banner and to stop treating the two prices as one column.
		"mixedTypes": mixedTypes(found),
		// distanceKm stays the venue-to-venue matrix it has always been. The
		// caller's own distance is per venue, above.
		"distanceKm":      distanceMatrix(found),
		"comparablePrice": comparablePrice(found),
		// Tells the client whether a nil distanceKm means "no location sent"
		// or "this venue has no coordinates".
		"userLocation": here.OK,
	})
}

// parseCompareIDs validates the id list before any of it reaches SQL.
//
// Duplicates are rejected rather than silently collapsed: comparing a venue
// with itself is a client bug, and returning two identical columns hides it.
func parseCompareIDs(raw string) ([]string, string) {
	parts := strings.Split(raw, ",")
	ids := make([]string, 0, len(parts))
	seen := map[string]bool{}
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if !httpx.ValidUUID(p) {
			return nil, "Each id must be a valid UUID"
		}
		if seen[p] {
			return nil, "The same venue cannot be compared with itself"
		}
		seen[p] = true
		ids = append(ids, p)
	}
	switch {
	case len(ids) < 2:
		return nil, "At least 2 venue ids are required to compare"
	case len(ids) > maxCompare:
		return nil, "At most 3 venues can be compared at once"
	}
	return ids, ""
}

func toCompareVenue(f repository.Facility) compareVenue {
	status := f.Status
	if status == "" {
		status = "APPROVED"
	}
	eventCodes := f.EventCodes
	if eventCodes == nil {
		eventCodes = []string{}
	}
	events := eventtypes.Views(f.EventCodes)
	if events == nil {
		events = []eventtypes.EventType{}
	}
	policies := f.Policies
	if policies == nil {
		policies = []repository.Policy{}
	}
	faqs := f.Faqs
	if faqs == nil {
		faqs = []repository.FAQ{}
	}
	reviews := f.Reviews
	if reviews == nil {
		reviews = []repository.Review{}
	}
	images := f.Images
	if images == nil {
		images = []repository.Image{}
	}
	amenities := f.Amenities
	if amenities == nil {
		amenities = []repository.Amenity{}
	}

	v := compareVenue{
		ID: f.ID, Name: f.Name, Type: venuetype.API(f.Type), Description: f.Description,
		City: f.City, Address: f.FullAddress,
		State: f.State, Zipcode: f.Zipcode, Country: f.Country,
		Status: status, IsVerified: f.IsVerified, IsFeatured: f.IsFeatured,
		AvgRating: f.AvgRating, ReviewCount: f.ReviewCount, StarRating: f.StarRating,
		StartingPrice: f.StartingPrice, DiscountPercent: f.DiscountPercent, DiscountLabel: f.DiscountLabel,
		DiscountedPrice: f.DiscountedPrice, HasDiscount: f.HasDiscount,
		AdminDiscountCouponCode: f.AdminDiscountCouponCode, AdminDiscountPrice: f.AdminDiscountPrice,
		AdminDiscountPercentage: f.AdminDiscountPercentage,
		CheckInTime:             f.CheckInTime, CheckOutTime: f.CheckOutTime,
		CoupleFriendly:          hotelOnlyBool(f.Type, f.CoupleFriendly),
		LocalIdAccepted:         hotelOnlyBool(f.Type, f.LocalIdAccepted),
		CapacityPax:             f.CapacityPax, SeatingCapacity: f.SeatingCapacity,
		FloatingCapacity: f.FloatingCapacity, AreaSqft: f.AreaSqft,
		BasePricePerDay: f.BasePricePerDay, MinBookingSize: f.MinBookingSize,
		Lat: f.Lat, Lng: f.Lng,
		Price: comparePrice{
			StartingPrice: f.StartingPrice, DiscountedPrice: f.DiscountedPrice,
			DiscountPercent: f.DiscountPercent, DiscountLabel: f.DiscountLabel,
			HasDiscount: f.HasDiscount,
			Unit:        priceUnit(f.Type), Display: priceLabel(f.Type),
		},
		EventCodes:   eventCodes,
		Events:       events,
		Policies:     policies,
		Faqs:         faqs,
		Reviews:      reviews,
		Images:       images,
		Amenities:    amenities,
		AmenityCodes: []string{},
		Missing:      []string{},
	}
	for _, a := range images {
		if a.URL != "" {
			url := a.URL
			v.CoverImage = &url
			break
		}
	}
	for _, a := range amenities {
		v.AmenityCodes = append(v.AmenityCodes, amenityKey(a))
	}

	// What this venue does not publish. Reported rather than defaulted: a
	// missing price is not a free venue, and a missing capacity is not zero
	// guests.
	if f.StartingPrice == nil {
		v.Missing = append(v.Missing, "startingPrice")
	}
	if f.CapacityPax == nil && f.SeatingCapacity == nil && f.FloatingCapacity == nil {
		v.Missing = append(v.Missing, "capacity")
	}
	if f.AreaSqft == nil {
		v.Missing = append(v.Missing, "areaSqft")
	}
	if v.CoverImage == nil {
		v.Missing = append(v.Missing, "coverImage")
	}
	if f.Lat == nil || f.Lng == nil {
		v.Missing = append(v.Missing, "location")
	}
	return v
}

func priceUnit(t string) string {
	if t == "HOTEL" {
		return unitPerNight
	}
	return unitPerEventDay
}

func priceLabel(t string) string {
	if t == "HOTEL" {
		return "per night"
	}
	return "per event day"
}

// amenityKey prefers the code, which is stable, and falls back to the name for
// rows where code is NULL. Without the fallback those amenities would all share
// an empty key and collapse into one row.
func hotelOnlyBool(facilityType string, v *bool) *bool {
	if facilityType != "HOTEL" {
		return nil
	}
	return v
}

func amenityKey(a repository.Amenity) string {
	if a.Code != nil && *a.Code != "" {
		return *a.Code
	}
	return a.Name
}

// amenityMatrix is the union of every venue's amenities, each with a per-venue
// present flag in the venues' order.
func amenityMatrix(fs []repository.Facility) []compareAmenityRow {
	names := map[string]string{}
	has := map[string]map[int]bool{}
	for i, f := range fs {
		for _, a := range f.Amenities {
			k := amenityKey(a)
			names[k] = a.Name
			if has[k] == nil {
				has[k] = map[int]bool{}
			}
			has[k][i] = true
		}
	}

	keys := make([]string, 0, len(names))
	for k := range names {
		keys = append(keys, k)
	}
	// Sorted by display name so the matrix is stable between calls; a map's
	// iteration order would reshuffle the table on every refresh.
	sort.Slice(keys, func(i, j int) bool { return names[keys[i]] < names[keys[j]] })

	rows := make([]compareAmenityRow, 0, len(keys))
	for _, k := range keys {
		row := compareAmenityRow{Code: k, Name: names[k], Present: make([]bool, len(fs)), AllHave: true}
		count := 0
		for i := range fs {
			if has[k][i] {
				row.Present[i] = true
				count++
			} else {
				row.AllHave = false
			}
		}
		row.NoneHave = count == 0
		rows = append(rows, row)
	}
	return rows
}

func mixedTypes(fs []repository.Facility) bool {
	for i := 1; i < len(fs); i++ {
		if fs[i].Type != fs[0].Type {
			return true
		}
	}
	return false
}

// comparablePrice says whether the price column is like-for-like. False when
// the venues quote in different units, so the client can label the column
// rather than let a customer read 12,500 as cheaper than 185,000.
func comparablePrice(fs []repository.Facility) bool {
	for i := 1; i < len(fs); i++ {
		if priceUnit(fs[i].Type) != priceUnit(fs[0].Type) {
			return false
		}
	}
	return true
}

// distanceMatrix is the straight-line distance in km between each pair, in the
// venues' order. nil for a pair where either venue has no coordinates - 35 of
// 52 facilities still have none, and a guessed distance is worse than none.
func distanceMatrix(fs []repository.Facility) [][]*float64 {
	out := make([][]*float64, len(fs))
	for i := range fs {
		out[i] = make([]*float64, len(fs))
		for j := range fs {
			if i == j {
				zero := 0.0
				out[i][j] = &zero
				continue
			}
			if fs[i].Lat == nil || fs[i].Lng == nil || fs[j].Lat == nil || fs[j].Lng == nil {
				continue
			}
			d := geo.HaversineKm(*fs[i].Lat, *fs[i].Lng, *fs[j].Lat, *fs[j].Lng)
			out[i][j] = &d
		}
	}
	return out
}

// haversineKm is great-circle distance. Computed in Go rather than by the
// earthdistance extension because the coordinates are already loaded - a round
// trip to Postgres to subtract two numbers would be the slower option.
