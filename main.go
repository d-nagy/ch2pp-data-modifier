package main

import (
	"bufio"
	"flag"
	"fmt"
	"log"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"slices"
	"sync"
	"time"

	"github.com/bytedance/sonic"
	"github.com/bytedance/sonic/ast"
)

const alphabetWithSpaces string = "abcdef ghijklm nopqrst uvwxyz ABCDEF GHIKJKL MNOPQRST UVWXYZ"
const hexAlphabet string = "0123456789abcdef"

func randomString(rng *rand.Rand, length int, alphabet string) string {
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

type CAddress struct {
	Street1 string `json:"c_street_1"`
	Street2 string `json:"c_street_2"`
	City    string `json:"c_city"`
	State   string `json:"c_state"`
	Zip     string `json:"c_zip"`
}

type CroAddress struct {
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
	Address             CroAddress       `json:"cro_si_address"`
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

var purchase_history_key = []byte(",\"c_purchase_history\":")
var terminator = []byte("}\n")

func generateRecentOrder(
	rng *rand.Rand,
	trackingUpdates []TrackingUpdate,
	orderID int64,
	cSinceTime time.Time,
	address CAddress,
) RecentOrder {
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
			Datetime: recentOrderDate.Add(time.Duration(float64(time.Hour) * totalHours)).
				Format(layout),
		}
		trackingUpdates[numUpdates] = newUpdate
		numUpdates++
		recentOrderStatus = statusByDescription[description]
	}

	var specialInstructions string
	if rng.Float64() < 0.1 {
		specialInstructions = randomString(rng, 20+rng.Intn(50), alphabetWithSpaces)
	} else {
		specialInstructions = ""
	}
	shippingInfo := ShippingInfo{
		SpecialInstructions: specialInstructions,
		TrackingNo:          randomString(rng, 20, hexAlphabet),
		SigRequired:         rng.Float64() < 0.05,
		Address: CroAddress{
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

func generatePurchaseHistory(
	rng *rand.Rand,
	recentOrders []RecentOrder,
	trackingUpdates []TrackingUpdate,
	cID int64,
	cSince time.Time,
	cAddresses []CAddress,
) PurchaseHistory {
	for i := range recentOrders {
		address := cAddresses[rng.Intn(len(cAddresses))]
		recentOrders[i] = generateRecentOrder(
			rng,
			trackingUpdates,
			cID+int64(i*numUniqueCustomerIDs),
			cSince,
			address,
		)
	}

	return PurchaseHistory{
		TotalOrders:  3 + rng.Intn(22),
		RecentOrders: recentOrders,
	}
}

func convertFile(
	inputFilepath string,
	outputFilepath string,
	rng *rand.Rand,
	wbufsize int,
	recentOrders []RecentOrder,
	trackingUpdates []TrackingUpdate,
) int {
	inputFile, err := os.Open(inputFilepath)
	if err != nil {
		log.Fatalf("Failed to open %s: %s", inputFilepath, err)
	}
	defer inputFile.Close()

	outputFile, err := os.Create(outputFilepath)
	if err != nil {
		log.Fatalf("Failed to create %s: %s", outputFilepath, err)
	}
	defer outputFile.Close()

	scanner := bufio.NewScanner(inputFile)
	writer := bufio.NewWriterSize(outputFile, wbufsize)

	var cID, cSince, cAddresses ast.Node
	var cIDInt int64
	var cSinceStr, cAddressesRaw string
	var addresses []CAddress
	var purchaseHistory PurchaseHistory

	recordsProcessed := 0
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
			log.Fatalf("Failed to get c_addresses from JSON: %s", err)
		}
		cAddressesRaw, err = cAddresses.Raw()
		if err != nil {
			log.Fatalf("Failed to get raw bytes for c_addresses from JSON: %s", err)
		}
		if err = sonic.UnmarshalString(cAddressesRaw, &addresses); err != nil {
			log.Fatalf("Failed to unmarshal c_addresses: %s", err)
		}

		purchaseHistory = generatePurchaseHistory(
			rng,
			recentOrders,
			trackingUpdates,
			cIDInt,
			cSinceTime,
			addresses,
		)
		marshalled, err := sonic.Marshal(purchaseHistory)
		if err != nil {
			log.Fatalf("Failed to marshal purchase history for c_id %d: %s", cIDInt, err)
		}

		outputLine := slices.Concat(
			input[:len(input)-1],
			purchase_history_key,
			marshalled,
			terminator,
		)

		_, err = writer.Write(outputLine)
		if err != nil {
			log.Fatalf("Failed to write output line for c_id %d: %s", cIDInt, err)
		}
		recordsProcessed += 1
	}
	defer writer.Flush()

	if err := scanner.Err(); err != nil {
		log.Fatalf("Error reading from %s: %s", inputFilepath, err)
	}

	return recordsProcessed
}

func worker(
	id int,
	jobs <-chan string,
	results chan<- int,
	wg *sync.WaitGroup,
	seed int64,
	wbufsize int,
	outputDir string,
) {
	defer wg.Done()

	rng := rand.New(rand.NewSource(seed + int64(id)))
	trackingUpdates := make([]TrackingUpdate, len(updateDescriptions))
	recentOrders := make([]RecentOrder, 3)
	recordsProcessed := 0

	for inputFilepath := range jobs {
		base := filepath.Base(inputFilepath)
		ext := filepath.Ext(base)
		inputFilenameWithoutExt := base[:len(base)-len(ext)]
		outputFilepath := filepath.Join(
			outputDir,
			fmt.Sprintf("%s_converted%s", inputFilenameWithoutExt, ext),
		)

		recordsProcessed += convertFile(
			inputFilepath,
			outputFilepath,
			rng,
			wbufsize,
			recentOrders,
			trackingUpdates,
		)
	}

	results <- recordsProcessed
}

var cpuprofile = flag.String("cpuprofile", "", "file to write cpu profile to")
var randomseed = flag.Int64("randomseed", time.Now().UnixNano(), "seed for data generation")
var wbufsize = flag.Int("wbufsize", 4096, "write buffer size in bytes")
var outputdir = flag.String("outputdir", "./", "directory to write converted JSON files to")
var workers = flag.Int("workers", runtime.NumCPU(), "maximum number of workers to spawn")

func main() {
	flag.Parse()

	t0 := time.Now()
	inputFilepaths := flag.Args()
	numFiles := len(inputFilepaths)
	numWorkers := min(*workers, numFiles)
	log.Printf("Files to process: %d", numFiles)
	log.Printf("Maximum goroutines asked for: %d", *workers)
	log.Printf("Number of CPUs: %d", runtime.NumCPU())
	log.Printf("Goroutines to start: %d", numWorkers)

	jobs := make(chan string, numFiles)
	results := make(chan int, numWorkers)

	if *cpuprofile != "" {
		f, err := os.Create(*cpuprofile)
		if err != nil {
			log.Fatal(err)
		}
		pprof.StartCPUProfile(f)
		defer pprof.StopCPUProfile()
	}

	var wg sync.WaitGroup
	log.Print("Starting goroutines...")
	for i := range min(*workers, numFiles) {
		wg.Add(1)
		go worker(i, jobs, results, &wg, *randomseed, *wbufsize, *outputdir)
	}

	for _, f := range inputFilepaths {
		jobs <- f
	}
	close(jobs)

	var timeTaken time.Duration
	go func() {
		wg.Wait()
		close(results)
		timeTaken = time.Since(t0)
		log.Print("All files processed.")
	}()

	var totalRecords int
	for r := range results {
		totalRecords += r
	}
	log.Printf("Total records processed: %d", totalRecords)
	log.Printf("Time taken (seconds): %.3f", timeTaken.Seconds())
	log.Printf("Speed (records/second): %.3f", float64(totalRecords)/timeTaken.Seconds())
}
