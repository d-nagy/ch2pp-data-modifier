package main

import (
	"bufio"
	"flag"
	"log"
	"math/rand"
	"os"
	"runtime/pprof"
	"slices"
	"time"

	"github.com/bytedance/sonic"
	"github.com/bytedance/sonic/ast"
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

const layout = "2006-01-02 15:04:05"

type TrackingUpdate struct {
	Description string `json:"cro_si_tu_description"`
	Datetime    string `json:"cro_si_tu_datetime"`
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
	OID           int64        `json:"cro_o_id"`
	Date          string       `json:"cro_date"`
	Status        string       `json:"cro_status"`
	PaymentMethod string       `json:"cro_payment_method"`
	ShippingInfo  ShippingInfo `json:"cro_shipping_info"`
}

type PurchaseHistory struct {
	TotalOrders  int           `json:"c_total_orders"`
	RecentOrders []RecentOrder `json:"c_recent_orders"`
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
var trackingUpdates = make([]TrackingUpdate, len(updateDescriptions))
var recentOrders = make([]RecentOrder, 3)

func generateRecentOrder(orderID int64, cSinceTime time.Time, address Address) RecentOrder {
	durationSinceOrder := time.Duration(rng.Int63n(int64(orderEndDate.Sub(cSinceTime))))
	hoursSinceOrder := durationSinceOrder.Hours()
	recentOrderDate := cSinceTime.Add(durationSinceOrder)

	totalHours := 0.0
	recentOrderStatus := statuses[3]

	numUpdates := 0
	for _, description := range updateDescriptions {
		maxHours, minHours := updateDurations[numUpdates][0], updateDurations[numUpdates][1]
		totalHours += (rng.Float64() * (maxHours - minHours)) + minHours
		if totalHours > hoursSinceOrder {
			break
		}
		newUpdate := TrackingUpdate{
			Description: description,
			Datetime:    recentOrderDate.Add(time.Duration(float64(time.Hour) * totalHours)).Format(layout),
		}
		trackingUpdates[numUpdates] = newUpdate
		numUpdates++
		recentOrderStatus = statusByDescription[description]
	}

	var specialInstructions string
	if rng.Float64() < 0.1 {
		specialInstructions = randomString(20+rng.Intn(50), alphabetWithSpaces)
	} else {
		specialInstructions = ""
	}
	shippingInfo := ShippingInfo{
		SpecialInstructions: specialInstructions,
		TrackingNo:          randomString(20, hexAlphabet),
		SigRequired:         rng.Float64() < 0.05,
		Address: Address{
			Street1: address.Street1,
			Street2: address.Street2,
			City:    address.City,
			State:   address.State,
			Zip:     address.Zip,
		},
		TrackingUpdates: trackingUpdates[:numUpdates],
	}

	return RecentOrder{
		OID:           orderID,
		Date:          recentOrderDate.Format(layout),
		Status:        recentOrderStatus,
		PaymentMethod: paymentMethods[rng.Intn(len(paymentMethods))],
		ShippingInfo:  shippingInfo,
	}
}

func generatePurchaseHistory(cID int64, cSince time.Time, cAddresses []Address) PurchaseHistory {
	for i := range recentOrders {
		address := cAddresses[rng.Intn(len(cAddresses))]
		recentOrders[i] = generateRecentOrder(cID+int64(i*numUniqueCustomerIDs), cSince, address)
	}

	return PurchaseHistory{
		TotalOrders:  3 + rng.Intn(22),
		RecentOrders: recentOrders,
	}
}

var rng *rand.Rand

var cpuprofile = flag.String("cpuprofile", "", "file to write cpu profile to")
var randomseed = flag.Int64("randomseed", time.Now().UnixNano(), "seed for data generation")
var wbufsize = flag.Int("wbufsize", 4096, "write buffer size in bytes")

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

	scanner := bufio.NewScanner(inputFile)
	writer := bufio.NewWriterSize(outputFile, *wbufsize)

	if *cpuprofile != "" {
		f, err := os.Create(*cpuprofile)
		if err != nil {
			log.Fatal(err)
		}
		pprof.StartCPUProfile(f)
		defer pprof.StopCPUProfile()
	}

	purchase_history_key := []byte(",\"c_purchase_history\":")
	terminator := []byte("}\n")

	var cID, cSince, cAddresses ast.Node
	var cIDInt int64
	var cSinceStr, cAddressesRaw string
	var addresses []Address
	var purchaseHistory PurchaseHistory

	for scanner.Scan() {
		input := scanner.Bytes()
		cID, err = sonic.Get(input, "c_id")
		if err != nil {
			log.Fatalf("Failed to get c_id from JSON: %s", err)
		}
		cIDInt, err = cID.Int64()
		if err != nil {
			log.Fatalf("Failed to parse c_id as integer from JSON: %s", err)
		}

		cSince, err = sonic.Get(input, "c_since")
		if err != nil {
			log.Fatalf("Failed to get c_since from JSON: %s", err)
		}
		cSinceStr, err = cSince.String()
		if err != nil {
			log.Fatalf("Failed parse c_since as string from JSON: %s", err)
		}
		cSinceTime, err := time.Parse(layout, cSinceStr)
		if err != nil {
			log.Fatalf("Failed to parse c_since as time.Time %s: %s", cSinceStr, err)
		}

		cAddresses, err = sonic.Get(input, "c_addresses")
		if err != nil {
			log.Fatalf("Failed to get c_since from JSON: %s", err)
		}
		cAddressesRaw, err = cAddresses.Raw()
		if err != nil {
			log.Fatalf("Failed to get raw bytes for c_addresses from JSON: %s", err)
		}
		if err = sonic.UnmarshalString(cAddressesRaw, &addresses); err != nil {
			log.Fatalf("Failed to unmarshal c_addresses: %s", err)
		}

		purchaseHistory = generatePurchaseHistory(cIDInt, cSinceTime, addresses)
		marshalled, err := sonic.Marshal(purchaseHistory)
		if err != nil {
			log.Fatalf("Failed to marshal purchase history for c_id %d: %s", cIDInt, err)
		}

		outputLine := slices.Concat(input[:len(input)-1], purchase_history_key, marshalled, terminator)

		_, err = writer.Write(outputLine)
		if err != nil {
			log.Fatalf("Failed to write output line for c_id %d: %s", cIDInt, err)
		}
	}
	defer writer.Flush()

	if err := scanner.Err(); err != nil {
		log.Fatalf("Error reading from %s: %s", inputFilename, err)
	}
}
