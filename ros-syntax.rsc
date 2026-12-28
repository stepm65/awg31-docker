# Parses the commands of our scripts one by one; every command sits inside :if (false) and never runs
{
:local bad 0
:local num 0
:local useA true
:local useB true
:put ("syntax test 2, RouterOS " . [/system/resource/get version])
:for part from=1 to=4 do={
  :local res [/tool/fetch url=("https://raw.githubusercontent.com/stepm65/awg31-docker/7cce9fb9c2d82ec41e96f28a07db0962e75ee33a/ros-syntax-" . $part . ".txt") output=user as-value]
  :local txt ($res->"data")
  :local pos [:find $txt "\n"]
  :while ([:typeof $pos] = "num") do={
    :local cmd (":if (false) do={ " . [:pick $txt 0 $pos] . " }")
    :set txt [:pick $txt ($pos + 1) [:len $txt]]
    :set num ($num + 1)
    :local kind "error"
    :local note ""
    :local badA true
    :local badB true
    :do {
      :local parsed [:parse $cmd]
      :set kind [:typeof $parsed]
      :if ($kind = "code") do={ :set badA false }
      :do { :set note [:pick [:tostr $parsed] 0 60] } on-error={}
      :foreach sign in={"syntax error"; "expected "; "bad command"} do={ :if ([:typeof [:find $note $sign]] = "num") do={ :set badA true } }
      $parsed
      :set badB false
    } on-error={}
    :if ($num = 1) do={ :if ($badA) do={ :set useA false }; :if ($badB) do={ :set useB false } }
    :if ($num = 2) do={ :if (!$badA) do={ :set useA false }; :if (!$badB) do={ :set useB false } }
    :if ($num <= 16) do={ :put ("probe " . $num . " A=" . $badA . " B=" . $badB . " " . $kind . " " . $note) }
    :if (($useA && $badA) || ($useB && $badB)) do={ :set bad ($bad + 1); :put ("BAD " . $num) }
    :set pos [:find $txt "\n"]
  }
}
/tool/fetch url="https://raw.githubusercontent.com/stepm65/awg31-docker/7cce9fb9c2d82ec41e96f28a07db0962e75ee33a/ros-probe.rsc" dst-path=ros-probe.rsc
:put ("tested " . $num . " of 1321, bad " . $bad . ", method A " . $useA . ", method B " . $useB)
}
