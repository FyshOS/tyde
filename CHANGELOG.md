# Changelog

This file lists the main changes with each version of the Tyde (previously FyneDesk) project.
More detailed release notes can be found on the [releases page](https://github.com/FyshOS/tyde/releases).

## Ongoing

### Added

* Clipboard module that tracks copy/paste buffer across app closures
* A Tyde mouse cursor theme, used by the desktop and by apps at the same size
* Cursor settings to choose from the installed mouse cursor themes

### Changed


### Fixed

* Apps lost their own mouse cursor (such as the text cursor) when the mouse entered the window
* Window border titlebar left and right corners are now resize handles

## 0.5.2 - 21 December 2026

### Added

* System monitor widgets in the bar showing CPU, RAM and network graphs
* Setting to disable the optional flashy effects
* Move a window to another desktop by switching desktop while dragging it

### Changed

* Abstract wallpaper options are back alongside the beach default
* Icon theme setting restored in the settings
* Desktop files update automatically when the Desktop folder changes
* Performance improvements across the desktop

### Fixed

* Windows with transparency in their content were drawn incorrectly
* Minimised windows could be lost on (re)start
* Pinning an app could pick the wrong application (#293)
* Bar icon lookup did not respect the icon theme
* Screensaver unlock fix for Arch Linux


## 0.5.1 - 4 December 2026

### Changed

* Only build the X11 desktop, removing the Wayland build dependency

### Fixed

* Update manager did not always work on a new install
* Screensaver bug fixes


## 0.5 - 22 November 2026

**Renamed to Tyde!**

### Added

* Built-in compositor written with Fyne, replacing the external `compton` dependency
* Window shadows, rounded corners, blurred overlay backgrounds and 3D desktop transitions
* Change window opacity with <meta> + mouse scroll
* Desktop "zoom out" overview to see all windows across desktops
* Pinned windows which stay in place when moving between desktops
* Variable numbers of virtual desktops, with optional names
* Animated welcome screen with network setup
* "Fathom" AI assistant with tabbed chats, local AI support and tools provided by modules
* `tyde_ctl` remote control tool for launching, desktop and window commands, and restart
* Desktop Files module showing Home, Trash and Settings on the desktop
* Launcher additions: unit conversion, large type, QR codes, web search fallback and more maths operators
* Emoji picker module
* On-screen keyboard module for tablet usage
* Flames, Christmas, eSheep and Sloth modules for a bit of fun
* Account management in settings, including fingerprint enrolment
* Update manager in settings
* Date, time and timezone settings
* Optionally remember passwords during authentication
* Support launching app actions as well as the main app
* Discover snap apps
* Scrolling, shortcuts and proper left/right click handling in the system tray

### Changed

* Remember window desktops and the selected desktop across a restart
* Settings redesigned with a "home screen" layout, and appearance changes apply immediately
* Show the desktop number or name when switching desktop
* New beach themed default wallpaper
* Removed the bottom aligned, expanding bar layout and icon zoom options
* Updated to Fyne 2.8 and its new threading model

### Fixed

* Large performance improvements in window dragging, animation and repainting
* Apps are sorted within their categories
* Timezone changes are now picked up whilst running
* Long-running sessions could crash when X resource IDs ran out
* Full-screen windows are recognised per monitor, and mirrored screens handled correctly
* GTK windows could be wrongly positioned at 0,0
* Windows were stretched or squashed during resize
* More robust wireless network lookup, including IPv6 and OpenBSD support
* Icon cache was not cleared when switching themes


## 0.4 - 2 March 2024

### Added

* Virtual desktops and pager widget
* Add support for permissions requests in apps
* Add systray module
* Support launching xscreenaver for screen lock
* Include a "Quake mode" terminal module using <meta>+` key

### Changed

* New "thin bars" layout of desktop by default
* Show a dialog to confirm before logging out
* Move to abstract light/dark backgrounds from Jost Grant
* Update to Fyne 2.4 theme with rounded corners
* Add app search to app bar
* Dim iconified windows in switcher

### Fixed

* Performance improvements in border painting
* Date widget could move behind clock in some configurations


## 0.3 - 17 December 2021

### Added

* Basic compositor support using `compton` backend
* Support brightnessctl support to brightness module
* Add a helper menu to each window
* Add network status module that uses connman-gtk to configure
* Add support for starting the Fyne Calculator (if installed) using the "calc" button on supported keyboards

### Changed

* Default terminal is now fyneterm (if installed) :)
* Update Fyne to 2.1 and refresh UI to match
* Improved switcher UI
* Re-designed the main menu to include links to standard apps

### Fixed

* Show 1.0 as default scale in Advanced settings page if none set
* Closing windows could leak resources to invisible windows
* Don't drag the window if tap starts on a button
* Global shortcuts did not work in some windows and menus
* Improved stability when switching apps or showing many windows
* Compilation on FreeBSD 13 failed due to dbus issue
* Removed FreeBSD requirement on installed glfw library dependency


## 0.2 - 22 March 2021

### Added

* Support for desktop notifications
* Created API for writing modules that plug in to FyneDesk
* Add keyboard shortcut support for modules
* Add volume control using pulseaudio
* Print screen support for desktop and window capture
* Crash logs are now saved before runner restarts the desktop
* Add urls, calculations and sound/brightness to launcher
* Add support for XPM icon format
* Double tap title bar to maximise
* Hover effects for window borders
* Add option to use 24h time
* Add support for "fake" transparency in X apps
* Drag border to exit un-maximize
* Support choosing between Alt and Win key for shortcuts
* Add AC power indicator to battery module
* Add option to change border button position
* Support pseudo transparency for apps like X terminals

### Changed

* Updated to latest Fyne theme
* Updated multi-monitor support
* Bar icons can be added and removed from a new right-click menu
* Move to makefile for system installation
* Search user's local directory for applications
* New Swedish Pine wallpaper by @Jacalz
* Better support for running in virtual machines
* Improved background selection for settings
* Account menu now appears over windows

### Fixed

* Communicate the desktop DPI for better support in apps not using GTK, Qt or EFL
* When starting with multiple screens that are not configured they overlap strangely (#129)
* Update scaling per-screen for Qt apps
* Drag and drop in Chrome browser (#156)
* Firefox does not enter Fullscreen (#110)
* Icon bar flicker when hovering
* Add BSD support for all status modules
* Fix 12h time format (#145)
* Killing Xorg with fynedesk_runner will not exit cleanly (#137)
* Menu opens with 0 height (#114)
* Allow resize from top corners (#113)
* Windows can be slow to move around (#165)
* Crash on fast alt-tab (#122)
* alt-space not reliable (#160)
* Moving windows on external screens shows screen tearing (#161)
* Applications can push other ones off the screen (#163)
* Reduce load/reload time by around 50%


## 0.1.3 - 15 April 2020

Renamed package to fyne.io/fynedesk and repository to github.com/fyne-io/fynedesk.


## 0.1.2 - 13 April 2020

Additional bug fixes and graphical tweaks on 0.1 release

### Added

* Initial support for BSD systems

### Changed

* Improved wording for account menu in embedded mode
* Simpler app bar configuration screen
* Updated default background for a winter scene

### Fixed

* GoLand editor loses focus on mouse click (#69)
* Fix a flicker on window borders when uncovered (#83)
* Respect the min and max hints of windows (#85)
* Update to latest Fyne release to match new scale calculations
* Drag and drop targets not found for many applications (#49)
* VLC opens a lot of windows (#70)
* Graphical glitches when Qt apps when scale < 1.0
* Improve loading of macOS apps and icons in embedded mode on darwin


## 0.1.1 - 30 December 2019

Bug fix release on 0.1

### Features

* Added key bindings for app launcher (open with Alt-Space)
* Add an about screen for FyneDesk

### Fixed

* Issue where application menus may not be aligned in maximised or full screen
* Fix crash if right clicking app launcher input field
* Correct issue where icon list may not be saved from settings


## 0.1 - 23 December 2019

This first release introduces the FyneDesk project to the Linux community.
FyneDesk is a full X11 window manager that can be used in place of software like
Gnome or KDE. Using the Fyne project means that it uses scalable vector graphics
throughout whilst providing excellent performance and stability.

### Features

* X11 window management and window borders
* Alt-Tab stack cycling for switching applications
* Application launcher
* Task and launch icon bar
* Battery and screen brightness controls
* Light and Dark themes
* Multiple monitor support

