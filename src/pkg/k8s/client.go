package k8s

import (
	"context"
	"fmt"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/fields"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/cache"
)

// PodInfo contains pod metadata
type PodInfo struct {
	Name      string
	Namespace string
	Node      string
	Labels    map[string]string
	IP        string
}

// ServiceInfo contains service metadata
type ServiceInfo struct {
	Name      string
	Namespace string
	Type      string
	ClusterIP string
}

// Client is a Kubernetes client with caching
type Client struct {
	clientset     kubernetes.Interface
	podInformer   cache.SharedIndexInformer
	svcInformer   cache.SharedIndexInformer
	endpInformer  cache.SharedIndexInformer
	
	mu            sync.RWMutex
	podsByIP      map[string]*PodInfo
	servicesByIP  map[string]*ServiceInfo
	
	stopCh        chan struct{}
}

// NewClient creates a new Kubernetes client
func NewClient() (*Client, error) {
	// Try in-cluster config first
	config, err := rest.InClusterConfig()
	if err != nil {
		// Fall back to kubeconfig
		return nil, fmt.Errorf("failed to get in-cluster config: %w", err)
	}

	clientset, err := kubernetes.NewForConfig(config)
	if err != nil {
		return nil, fmt.Errorf("failed to create clientset: %w", err)
	}

	client := &Client{
		clientset:    clientset,
		podsByIP:     make(map[string]*PodInfo),
		servicesByIP: make(map[string]*ServiceInfo),
		stopCh:       make(chan struct{}),
	}

	// Initialize informers
	if err := client.initInformers(); err != nil {
		return nil, err
	}

	return client, nil
}

// initInformers initializes Kubernetes informers
func (c *Client) initInformers() error {
	// Pod informer
	podListWatcher := cache.NewListWatchFromClient(
		c.clientset.CoreV1().RESTClient(),
		"pods",
		metav1.NamespaceAll,
		fields.Everything(),
	)

	c.podInformer = cache.NewSharedIndexInformer(
		podListWatcher,
		&corev1.Pod{},
		time.Minute,
		cache.Indexers{},
	)

	c.podInformer.AddEventHandler(cache.ResourceEventHandlerFuncs{
		AddFunc:    c.handlePodAdd,
		UpdateFunc: c.handlePodUpdate,
		DeleteFunc: c.handlePodDelete,
	})

	// Service informer
	svcListWatcher := cache.NewListWatchFromClient(
		c.clientset.CoreV1().RESTClient(),
		"services",
		metav1.NamespaceAll,
		fields.Everything(),
	)

	c.svcInformer = cache.NewSharedIndexInformer(
		svcListWatcher,
		&corev1.Service{},
		time.Minute,
		cache.Indexers{},
	)

	c.svcInformer.AddEventHandler(cache.ResourceEventHandlerFuncs{
		AddFunc:    c.handleServiceAdd,
		UpdateFunc: c.handleServiceUpdate,
		DeleteFunc: c.handleServiceDelete,
	})

	// Endpoints informer
	endpListWatcher := cache.NewListWatchFromClient(
		c.clientset.CoreV1().RESTClient(),
		"endpoints",
		metav1.NamespaceAll,
		fields.Everything(),
	)

	c.endpInformer = cache.NewSharedIndexInformer(
		endpListWatcher,
		&corev1.Endpoints{},
		time.Minute,
		cache.Indexers{},
	)

	c.endpInformer.AddEventHandler(cache.ResourceEventHandlerFuncs{
		AddFunc:    c.handleEndpointsAdd,
		UpdateFunc: c.handleEndpointsUpdate,
		DeleteFunc: c.handleEndpointsDelete,
	})

	// Start informers
	go c.podInformer.Run(c.stopCh)
	go c.svcInformer.Run(c.stopCh)
	go c.endpInformer.Run(c.stopCh)

	// Wait for initial sync
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if !cache.WaitForCacheSync(ctx.Done(), 
		c.podInformer.HasSynced,
		c.svcInformer.HasSynced,
		c.endpInformer.HasSynced) {
		return fmt.Errorf("failed to sync caches")
	}

	return nil
}

// Pod event handlers
func (c *Client) handlePodAdd(obj interface{}) {
	pod := obj.(*corev1.Pod)
	if pod.Status.PodIP == "" {
		return
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	c.podsByIP[pod.Status.PodIP] = &PodInfo{
		Name:      pod.Name,
		Namespace: pod.Namespace,
		Node:      pod.Spec.NodeName,
		Labels:    pod.Labels,
		IP:        pod.Status.PodIP,
	}
}

func (c *Client) handlePodUpdate(oldObj, newObj interface{}) {
	c.handlePodDelete(oldObj)
	c.handlePodAdd(newObj)
}

func (c *Client) handlePodDelete(obj interface{}) {
	pod := obj.(*corev1.Pod)
	if pod.Status.PodIP == "" {
		return
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	delete(c.podsByIP, pod.Status.PodIP)
}

// Service event handlers
func (c *Client) handleServiceAdd(obj interface{}) {
	svc := obj.(*corev1.Service)
	if svc.Spec.ClusterIP == "" || svc.Spec.ClusterIP == "None" {
		return
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	c.servicesByIP[svc.Spec.ClusterIP] = &ServiceInfo{
		Name:      svc.Name,
		Namespace: svc.Namespace,
		Type:      string(svc.Spec.Type),
		ClusterIP: svc.Spec.ClusterIP,
	}
}

func (c *Client) handleServiceUpdate(oldObj, newObj interface{}) {
	c.handleServiceDelete(oldObj)
	c.handleServiceAdd(newObj)
}

func (c *Client) handleServiceDelete(obj interface{}) {
	svc := obj.(*corev1.Service)
	if svc.Spec.ClusterIP == "" || svc.Spec.ClusterIP == "None" {
		return
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	delete(c.servicesByIP, svc.Spec.ClusterIP)
}

// Endpoints event handlers
func (c *Client) handleEndpointsAdd(obj interface{}) {
	// Handle endpoint IPs for services
	endpoints := obj.(*corev1.Endpoints)
	
	// Get associated service
	svcObj, exists, err := c.svcInformer.GetStore().GetByKey(endpoints.Namespace + "/" + endpoints.Name)
	if !exists || err != nil {
		return
	}
	
	svc := svcObj.(*corev1.Service)
	svcInfo := &ServiceInfo{
		Name:      svc.Name,
		Namespace: svc.Namespace,
		Type:      string(svc.Spec.Type),
		ClusterIP: svc.Spec.ClusterIP,
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	// Map endpoint IPs to service
	for _, subset := range endpoints.Subsets {
		for _, addr := range subset.Addresses {
			c.servicesByIP[addr.IP] = svcInfo
		}
	}
}

func (c *Client) handleEndpointsUpdate(oldObj, newObj interface{}) {
	c.handleEndpointsDelete(oldObj)
	c.handleEndpointsAdd(newObj)
}

func (c *Client) handleEndpointsDelete(obj interface{}) {
	endpoints := obj.(*corev1.Endpoints)

	c.mu.Lock()
	defer c.mu.Unlock()

	// Remove endpoint IPs
	for _, subset := range endpoints.Subsets {
		for _, addr := range subset.Addresses {
			// Only delete if it's not a ClusterIP
			if svc, exists := c.servicesByIP[addr.IP]; exists && svc.ClusterIP != addr.IP {
				delete(c.servicesByIP, addr.IP)
			}
		}
	}
}

// GetPodByIP returns pod info by IP
func (c *Client) GetPodByIP(ip string) *PodInfo {
	c.mu.RLock()
	defer c.mu.RUnlock()

	if pod, exists := c.podsByIP[ip]; exists {
		// Return a copy
		podCopy := *pod
		return &podCopy
	}
	return nil
}

// GetServiceByIP returns service info by IP
func (c *Client) GetServiceByIP(ip string) *ServiceInfo {
	c.mu.RLock()
	defer c.mu.RUnlock()

	if svc, exists := c.servicesByIP[ip]; exists {
		// Return a copy
		svcCopy := *svc
		return &svcCopy
	}
	return nil
}

// Stop stops the client
func (c *Client) Stop() {
	close(c.stopCh)
}