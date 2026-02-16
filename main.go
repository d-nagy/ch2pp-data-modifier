package main

import (
	"encoding/json"
	"flag"
	"github.com/bytedance/sonic"
	"io"
	"log"
	"math/rand"
	"os"
	"runtime/pprof"
	"time"
)

const alphabetWithSpaces string = "abcdef ghijklm nopqrst uvwxyz ABCDEF GHIKJKL MNOPQRST UVWXYZ"
const hexAlphabet string = "0123456789abcdef"

func randomString(length int, alphabet string) string {
	bytes := make([]byte, length)
	for i := range length {
		bytes[i] = alphabet[rng.Intn(len(alphabet))]
	}
	return string(bytes)
}

type JSONTime struct {
	time.Time
}

const layout = "2006-01-02 15:04:05"

func (jt *JSONTime) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		return err
	}
	t, err := time.Parse(layout, s)
	if err != nil {
		return err
	}
	jt.Time = t
	return nil
}

func (jt JSONTime) MarshalJSON() ([]byte, error) {
	return json.Marshal(jt.Format(layout))
}

type TrackingUpdate struct {
	Description string   `json:"cro_si_tu_description"`
	Datetime    JSONTime `json:"cro_si_tu_datetime"`
}

type Address struct {
	Street1 string `json:"cro_si_street_1"`
	Street2 string `json:"cro_si_street_2"`
	City    string `json:"cro_si_city"`
	State   string `json:"cro_si_state"`
	Zip     string `json:"cro_si_zip"`
}

type ShippingInfo struct {
	SpecialInstructions string           `json:"cro_si_special_instructions"`
	TrackingNo          string           `json:"cro_si_tracking_no"`
	SigRequired         bool             `json:"cro_si_sig_required"`
	Address             Address          `json:"cro_si_address"`
	TrackingUpdates     []TrackingUpdate `json:"cro_si_tracking_updates"`
}

type RecentOrder struct {
	OID           int          `json:"cro_o_id"`
	Date          JSONTime     `json:"cro_date"`
	Status        string       `json:"cro_status"`
	PaymentMethod string       `json:"cro_payment_method"`
	ShippingInfo  ShippingInfo `json:"cro_shipping_info"`
}

type PurchaseHistory struct {
	TotalOrders  int           `json:"c_total_orders"`
	RecentOrders []RecentOrder `json:"c_recent_orders"`
}

type Customer struct {
	ID       int     `json:"c_id"`
	DID      int     `json:"c_d_id"`
	WID      int     `json:"c_w_id"`
	Discount float64 `json:"c_discount"`
	Credit   string  `json:"c_credit"`
	Name     struct {
		First  string `json:"c_first"`
		Middle string `json:"c_middle"`
		Last   string `json:"c_last"`
	} `json:"c_name"`
	CreditLim   float64 `json:"c_credit_lim"`
	Balance     float64 `json:"c_balance"`
	YtdPayment  float64 `json:"c_ytd_payment"`
	PaymentCnt  int     `json:"c_payment_cnt"`
	DeliveryCnt int     `json:"c_delivery_cnt"`
	Addresses   []struct {
		AddressKind string `json:"c_address_kind"`
		Street1     string `json:"c_street_1"`
		Street2     string `json:"c_street_2"`
		City        string `json:"c_city"`
		State       string `json:"c_state"`
		Zip         string `json:"c_zip"`
	} `json:"c_addresses"`
	Phones []struct {
		PhoneKind   string `json:"c_phone_kind"`
		PhoneNumber string `json:"c_phone_number"`
	} `json:"c_phones"`
	Since           JSONTime        `json:"c_since"`
	ItemCategories  []string        `json:"c_item_categories"`
	Data            string          `json:"c_data"`
	Key             string          `json:"key"`
	PurchaseHistory PurchaseHistory `json:"c_purchase_history"`
}

const numUniqueCustomerIDs = 3000

var orderEndDate = time.Date(2020, time.August, 2, 0, 0, 0, 0, time.UTC)
var statuses = [...]string{"delivered", "delivering", "dispatched", "new"}
var paymentMethods = [...]string{"visa", "mastercard", "amex", "paypal", "giftcard"}
var updateDescriptions = [...]string{
	"Shipping number assigned",
	"Package left carrier facility",
	"Package arrived at final delivery station",
	"Package out for delivery",
	"Package delivered",
}
var statusByDescription = map[string]string{
	updateDescriptions[0]: statuses[3],
	updateDescriptions[1]: statuses[2],
	updateDescriptions[2]: statuses[2],
	updateDescriptions[3]: statuses[1],
	updateDescriptions[4]: statuses[0],
}
var updateDurations = [...][2]float64{ // in hours
	{6, 48},
	{6, 7 * 24},
	{12, 28 * 24},
	{12, 7 * 24},
	{12, 24},
}

func generateRecentOrder(orderID int, customer *Customer) RecentOrder {
	durationSinceOrder := time.Duration(rng.Int63n(int64(orderEndDate.Sub(customer.Since.Time))))
	hoursSinceOrder := durationSinceOrder.Hours()
	recentOrderDate := customer.Since.Time.Add(durationSinceOrder)

	trackingUpdates := make([]TrackingUpdate, 0, len(updateDescriptions))
	totalHours := 0.0
	recentOrderStatus := statuses[3]

	for i, description := range updateDescriptions {
		maxHours, minHours := updateDurations[i][0], updateDurations[i][1]
		totalHours += (rng.Float64() * (maxHours - minHours)) + minHours
		if totalHours > hoursSinceOrder {
			break
		}
		newUpdate := TrackingUpdate{
			Description: description,
			Datetime:    JSONTime{recentOrderDate.Add(time.Duration(float64(time.Hour) * totalHours))},
		}
		trackingUpdates = append(trackingUpdates, newUpdate)
		recentOrderStatus = statusByDescription[description]
	}

	var specialInstructions string
	if rng.Float64() < 0.1 {
		specialInstructions = randomString(20+rng.Intn(50), alphabetWithSpaces)
	} else {
		specialInstructions = ""
	}
	customerAddress := &customer.Addresses[rng.Intn(len(customer.Addresses))]
	shippingInfo := ShippingInfo{
		SpecialInstructions: specialInstructions,
		TrackingNo:          randomString(20, hexAlphabet),
		SigRequired:         rng.Float64() < 0.05,
		Address: Address{
			Street1: customerAddress.Street1,
			Street2: customerAddress.Street2,
			City:    customerAddress.City,
			State:   customerAddress.State,
			Zip:     customerAddress.Zip,
		},
		TrackingUpdates: trackingUpdates,
	}

	return RecentOrder{
		OID:           orderID,
		Date:          JSONTime{recentOrderDate},
		Status:        recentOrderStatus,
		PaymentMethod: paymentMethods[rng.Intn(len(paymentMethods))],
		ShippingInfo:  shippingInfo,
	}
}

func addPurchaseHistory(customer *Customer) {
	recentOrders := make([]RecentOrder, 3)
	for i := range recentOrders {
		recentOrders[i] = generateRecentOrder(customer.ID+(i*numUniqueCustomerIDs), customer)
	}

	customer.PurchaseHistory = PurchaseHistory{
		TotalOrders:  3 + rng.Intn(22),
		RecentOrders: recentOrders,
	}
}

var rng *rand.Rand

var cpuprofile = flag.String("cpuprofile", "", "write cpu profile to file")
var randomseed = flag.Int64("randomseed", time.Now().UnixNano(), "seed for random data generator")

func main() {
	flag.Parse()

	rng = rand.New(rand.NewSource(*randomseed))

	inputFilename := flag.Args()[0]
	inputFile, err := os.Open(inputFilename)
	if err != nil {
		log.Fatalf("Failed to open %s: %s", inputFilename, err)
		return
	}
	defer inputFile.Close()

	outputFilename := "customer_with_history.json"
	outputFile, err := os.Create(outputFilename)
	if err != nil {
		log.Fatalf("Failed to create %s: %s", outputFilename, err)
		return
	}
	defer outputFile.Close()

	decoder := sonic.ConfigDefault.NewDecoder(inputFile)
	encoder := sonic.ConfigDefault.NewEncoder(outputFile)

	if *cpuprofile != "" {
		f, err := os.Create(*cpuprofile)
		if err != nil {
			log.Fatal(err)
		}
		pprof.StartCPUProfile(f)
		defer pprof.StopCPUProfile()
	}

	for {
		var customer Customer
		// Do we have to decode the entire thing? We only need c_id, c_since and one value from
		// c_addresses.
		if err := decoder.Decode(&customer); err == io.EOF {
			break
		} else if err != nil {
			log.Fatalf("Failed to decode JSON from %s: %s", inputFilename, err)
			return
		}

		addPurchaseHistory(&customer)

		// Do we have to encode the entire thing? We are only adding a field. We should only have to
		// encode the new part, and maybe just splice it into the existing string
		if err := encoder.Encode(&customer); err != nil {
			log.Fatalf("Failed to encode JSON to %s: %s", inputFilename, err)
			return
		}
	}
}
