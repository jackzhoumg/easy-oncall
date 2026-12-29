package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/scheme"
)

const GroupName = "oncall.easy.dev"

var (
	GroupVersion  = schema.GroupVersion{Group: GroupName, Version: "v1alpha1"}
	SchemeBuilder = &scheme.Builder{GroupVersion: GroupVersion}
	AddToScheme   = SchemeBuilder.AddToScheme
)

func init() {
	SchemeBuilder.Register(
		&Probe{}, &ProbeList{},
		&Monitor{}, &MonitorList{},
		&Silence{}, &SilenceList{},
		&Heartbeat{}, &HeartbeatList{},
	)
}

// Probe 声明一个探测点。Operator 会在平台创建同名 Probe，并拉起出站 Deployment。
type Probe struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              ProbeSpec   `json:"spec,omitempty"`
	Status            ProbeStatus `json:"status,omitempty"`
}

type ProbeSpec struct {
	Location            string `json:"location"`
	AllowPrivateTargets bool   `json:"allowPrivateTargets,omitempty"`
}

type ProbeStatus struct {
	PlatformID      string `json:"platformID,omitempty"`
	Phase           string `json:"phase,omitempty"`
	LastHeartbeatAt string `json:"lastHeartbeatAt,omitempty"`
	Message         string `json:"message,omitempty"`
}

type ProbeList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Probe `json:"items"`
}

// Monitor 声明完整拨测配置。删除 CR 时平台 Monitor 只停用，不物理删除历史结果。
type Monitor struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              MonitorSpec   `json:"spec,omitempty"`
	Status            MonitorStatus `json:"status,omitempty"`
}

type MonitorSpec struct {
	Type     string           `json:"type"`
	Interval string           `json:"interval,omitempty"`
	Timeout  string           `json:"timeout,omitempty"`
	Probes   []string         `json:"probes,omitempty"`
	HTTP     *MonitorHTTPSpec `json:"http,omitempty"`
	TCP      *MonitorTCPSpec  `json:"tcp,omitempty"`
	DNS      *MonitorDNSSpec  `json:"dns,omitempty"`
	ICMP     *MonitorICMPSpec `json:"icmp,omitempty"`
	SSL      *MonitorSSLSpec  `json:"ssl,omitempty"`
	Alert    MonitorAlertSpec `json:"alert"`
}

type MonitorHTTPSpec struct {
	URL            string `json:"url"`
	Method         string `json:"method,omitempty"`
	ExpectedStatus []int  `json:"expectedStatus,omitempty"`
	Keyword        string `json:"keyword,omitempty"`
}

type MonitorTCPSpec struct {
	Host string `json:"host"`
	Port int    `json:"port"`
}

type MonitorDNSSpec struct {
	Name       string `json:"name"`
	RecordType string `json:"recordType,omitempty"`
}

type MonitorICMPSpec struct {
	Host string `json:"host"`
}

type MonitorSSLSpec struct {
	Host string `json:"host"`
	Port int    `json:"port,omitempty"`
}

type MonitorAlertSpec struct {
	Service  string `json:"service"`
	Severity string `json:"severity,omitempty"`
}

type MonitorStatus struct {
	PlatformID      string `json:"platformID,omitempty"`
	LastStatus      string `json:"lastStatus,omitempty"`
	ConsecutiveFail int32  `json:"consecutiveFail,omitempty"`
	Message         string `json:"message,omitempty"`
}

type MonitorList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Monitor `json:"items"`
}

// Silence 把集群侧静默同步到平台。
type Silence struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              SilenceSpec   `json:"spec,omitempty"`
	Status            SilenceStatus `json:"status,omitempty"`
}

type SilenceSpec struct {
	Service  string            `json:"service,omitempty"`
	Matchers map[string]string `json:"matchers,omitempty"`
	StartsAt string            `json:"startsAt"`
	EndsAt   string            `json:"endsAt"`
	Comment  string            `json:"comment,omitempty"`
}

type SilenceStatus struct {
	PlatformID string `json:"platformID,omitempty"`
	Message    string `json:"message,omitempty"`
}

type SilenceList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Silence `json:"items"`
}

// Heartbeat 为集群内 Job/CronJob 提供打卡约定。打卡令牌放在 Secret，不写进 CR status。
type Heartbeat struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`
	Spec              HeartbeatSpec   `json:"spec,omitempty"`
	Status            HeartbeatStatus `json:"status,omitempty"`
}

type HeartbeatSpec struct {
	Service  string `json:"service"`
	Interval string `json:"interval,omitempty"`
	Severity string `json:"severity,omitempty"`
}

type HeartbeatStatus struct {
	PlatformID   string `json:"platformID,omitempty"`
	SecretName   string `json:"secretName,omitempty"`
	HeartbeatURL string `json:"heartbeatURL,omitempty"`
	Message      string `json:"message,omitempty"`
}

type HeartbeatList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`
	Items           []Heartbeat `json:"items"`
}

func (in *Probe) DeepCopyObject() runtime.Object {
	out := *in
	return &out
}
func (in *ProbeList) DeepCopyObject() runtime.Object {
	out := *in
	if in.Items != nil {
		out.Items = append([]Probe(nil), in.Items...)
	}
	return &out
}
func (in *Monitor) DeepCopyObject() runtime.Object {
	out := *in
	if in.Spec.Probes != nil {
		out.Spec.Probes = append([]string(nil), in.Spec.Probes...)
	}
	if in.Spec.HTTP != nil {
		httpCopy := *in.Spec.HTTP
		if in.Spec.HTTP.ExpectedStatus != nil {
			httpCopy.ExpectedStatus = append([]int(nil), in.Spec.HTTP.ExpectedStatus...)
		}
		out.Spec.HTTP = &httpCopy
	}
	if in.Spec.TCP != nil {
		tcp := *in.Spec.TCP
		out.Spec.TCP = &tcp
	}
	if in.Spec.DNS != nil {
		dns := *in.Spec.DNS
		out.Spec.DNS = &dns
	}
	if in.Spec.ICMP != nil {
		icmp := *in.Spec.ICMP
		out.Spec.ICMP = &icmp
	}
	if in.Spec.SSL != nil {
		ssl := *in.Spec.SSL
		out.Spec.SSL = &ssl
	}
	return &out
}
func (in *MonitorList) DeepCopyObject() runtime.Object {
	out := *in
	if in.Items != nil {
		out.Items = make([]Monitor, len(in.Items))
		for i := range in.Items {
			out.Items[i] = *in.Items[i].DeepCopyObject().(*Monitor)
		}
	}
	return &out
}
func (in *Silence) DeepCopyObject() runtime.Object {
	out := *in
	if in.Spec.Matchers != nil {
		out.Spec.Matchers = make(map[string]string, len(in.Spec.Matchers))
		for k, v := range in.Spec.Matchers {
			out.Spec.Matchers[k] = v
		}
	}
	return &out
}
func (in *SilenceList) DeepCopyObject() runtime.Object {
	out := *in
	if in.Items != nil {
		out.Items = append([]Silence(nil), in.Items...)
	}
	return &out
}
func (in *Heartbeat) DeepCopyObject() runtime.Object {
	out := *in
	return &out
}
func (in *HeartbeatList) DeepCopyObject() runtime.Object {
	out := *in
	if in.Items != nil {
		out.Items = append([]Heartbeat(nil), in.Items...)
	}
	return &out
}
